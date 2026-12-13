package build

import (
	"encoding/csv"
	"fmt"
	"math"
	"nsgo/chart"
	"nsgo/flags"
	"nsgo/msg"
	"nsgo/tools"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

var Success = "campaign succeeded"

var (
	ns3Dir, outDir, speedsRaw, protoRaw, testFile, source string
	runs                                                  int
	speeds                                                []int
	protocols                                             []string
)

var metrics = []string{"tx", "rx", "lost", "pdr", "throughput_kbps", "delay_ms",
	"ctrl_pkts", "ctrl_bytes", "nrl", "recovery_s", "path_pct"}

func Init() tools.Error {
	flags.DescTool("nsgo compare AODV et OLSR sous ns-3:\n\t nsgo [options] <manet-aodv-olsr.cc>\n")
	flags.StringVar(&ns3Dir, "ns3", ".", "ns-3 root directory (contains ./ns3)")
	flags.StringVar(&outDir, "outdir", "results", "output directory")
	flags.StringVar(&speedsRaw, "speeds", "0,1,5,10,20", "node speeds in m/s")
	flags.StringVar(&protoRaw, "protocols", "aodv,olsr", "protocols to compare")
	flags.IntVar(&runs, "runs", 10, "replications (seeds) per scenario")
	flags.StringVar(&testFile, "test", "", "campaign file (speeds=, protocols=, runs=, outdir=)")

	err := flags.Catch()
	if help := flags.UseHelp(); help != nil {
		return help
	}
	if err != nil {
		return tools.NewErrorf(err.Code(), "Parsing flags: %v", err)
	}
	if len(flags.Args) != 1 {
		return tools.NewErrorf(tools.ErrBuildGeneral, "exactly one .cc file is expected")
	}
	source = flags.Args[0]
	if testFile != "" {
		if err := parseTest(testFile); err != nil {
			return err
		}
	}
	var perr tools.Error
	if speeds, perr = tools.ParseTest(speedsRaw); perr != nil {
		return perr
	}
	protocols = strings.Split(protoRaw, ",")
	if runs < 1 {
		return tools.NewErrorf(tools.ErrBuildGeneral, "runs must be >= 1")
	}
	return nil
}

func parseTest(path string) tools.Error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return tools.NewErrorf(tools.ErrFileNotFound, "could not read test file: %v", err)
	}
	for _, line := range tools.Skipnl0(string(raw)) {
		if strings.HasPrefix(line, "//") {
			continue
		}
		key, val, e := tools.Treatline(strings.TrimRight(line, "\r"))
		if e != nil {
			return e
		}
		switch key {
		case "speeds":
			speedsRaw = val
		case "protocols":
			protoRaw = val
		case "outdir":
			outDir = val
		case "runs":
			if runs, err = strconv.Atoi(val); err != nil {
				return tools.NewErrorf(tools.ErrBuildGeneral, "invalid runs: %v", err)
			}
		default:
			return tools.NewErrorf(tools.ErrBuildGeneral, "unknown parameter %q", key)
		}
	}
	return nil
}

func run(dir, proto string, speed, seed int, brk, log bool, extra ...string) ([]float64, tools.Error) {
	if e := tools.Mkdir(dir); e != nil {
		return nil, e
	}
	name := strings.TrimSuffix(filepath.Base(source), ".cc")
	arg := fmt.Sprintf("%s --protocol=%s --speed=%d --seed=%d --break=%t --log=%t --outdir=%s",
		name, proto, speed, seed, brk, log, dir)
	if len(extra) > 0 {
		arg += " " + strings.Join(extra, " ")
	}
	cmd := exec.Command("./ns3", "run", "--no-build", arg)
	cmd.Dir = ns3Dir
	cmd.Stderr = msg.ErrorSplitter()
	out, err := cmd.Output()
	if err != nil {
		return nil, tools.NewErrorf(tools.ErrBuildGeneral, "%s: %v", arg, err)
	}
	for _, line := range strings.Split(string(out), "\n") {
		if !strings.HasPrefix(line, "RESULT,") {
			continue
		}
		f := strings.Split(strings.TrimSpace(line), ",")[5:]
		if len(f) != len(metrics) {
			break
		}
		vals := make([]float64, len(f))
		for i := range f {
			if vals[i], err = strconv.ParseFloat(f[i], 64); err != nil {
				return nil, tools.NewErrorf(tools.ErrBuildGeneral, "bad value %q: %v", f[i], err)
			}
		}
		return vals, nil
	}
	return nil, tools.NewErrorf(tools.ErrBuildGeneral, "no valid RESULT line for %s", arg)
}

func meanCI(v []float64) (float64, float64) {
	n := len(v)
	if n == 0 {
		return 0, 0
	}
	var m, s float64
	for _, x := range v {
		m += x / float64(n)
	}
	if n < 2 {
		return m, 0
	}
	for _, x := range v {
		s += (x - m) * (x - m)
	}
	t := []float64{12.706, 4.303, 3.182, 2.776, 2.571, 2.447, 2.365, 2.306, 2.262}
	q := 1.96
	if n-2 < len(t) {
		q = t[n-2]
	}
	return m, q * math.Sqrt(s/float64(n-1)/float64(n))
}

func Campaign() tools.Error {
	var errs error
	if outDir, errs = filepath.Abs(outDir); errs != nil {
		return tools.NewErrorf(tools.ErrBuildGeneral, "bad outdir: %v", errs)
	}
	if e := tools.PurgeDir(filepath.Join(outDir, "runs")); e != nil {
		return e
	}
	if e := tools.Mkdir(filepath.Join(outDir, "charts")); e != nil {
		return e
	}
	code, err := os.ReadFile(source)
	if err != nil {
		return tools.NewErrorf(tools.ErrFileNotFound, "%v", err)
	}
	if err := os.WriteFile(filepath.Join(ns3Dir, "scratch", filepath.Base(source)), code, 0644); err != nil {
		return tools.NewErrorf(tools.ErrBuildGeneral, "cannot copy to scratch: %v", err)
	}
	msg.INFOln("building ns-3")
	b := exec.Command("./ns3", "build")
	b.Dir = ns3Dir
	b.Stdout, b.Stderr = os.Stdout, os.Stderr
	if err := b.Run(); err != nil {
		return tools.NewErrorf(tools.ErrBuildGeneral, "ns-3 build: %v", err)
	}

	all, err := os.Create(filepath.Join(outDir, "results.csv"))
	if err != nil {
		return tools.NewErrorf(tools.ErrBuildGeneral, "%v", err)
	}
	defer all.Close()
	sum, err := os.Create(filepath.Join(outDir, "summary.csv"))
	if err != nil {
		return tools.NewErrorf(tools.ErrBuildGeneral, "%v", err)
	}
	defer sum.Close()
	aw, sw := csv.NewWriter(all), csv.NewWriter(sum)
	defer aw.Flush()
	defer sw.Flush()
	aw.Write(append([]string{"scenario", "protocol", "speed", "seed"}, metrics...))
	head := []string{"scenario", "protocol", "speed"}
	for _, m := range metrics {
		head = append(head, m, m+"_ci95")
	}
	sw.Write(head)

	table := chart.Table{}
	series := map[string][]float64{}
	types := map[string]map[string]float64{}

	do := func(scen, proto string, speed int) tools.Error {
		cols := make([][]float64, len(metrics))
		for seed := 1; seed <= runs; seed++ {
			dir := filepath.Join(outDir, "runs", fmt.Sprintf("%s-%s-v%d-s%d", scen, proto, speed, seed))
			brk := scen == "break"
			vals, e := run(dir, proto, speed, seed, brk, seed == 1 && speed == 0)
			if e != nil {
				return e
			}
			row := []string{scen, proto, strconv.Itoa(speed), strconv.Itoa(seed)}
			for i, v := range vals {
				row = append(row, strconv.FormatFloat(v, 'f', 3, 64))
				if metrics[i] != "recovery_s" || v >= 0 {
					cols[i] = append(cols[i], v)
				}
			}
			aw.Write(row)
			if speed == 0 {
				key := scen + "/" + proto
				if series[key] == nil {
					series[key] = make([]float64, 100)
				}
				pts, e := chart.ReadSeries(filepath.Join(dir, "series.csv"))
				if e != nil {
					return e
				}
				for i := range pts {
					series[key][i] += pts[i] / float64(runs)
				}
				counts, e := chart.ReadCounts(filepath.Join(dir, "messages.csv"))
				if e != nil {
					return e
				}
				if types[key] == nil {
					types[key] = map[string]float64{}
				}
				for k, v := range counts {
					types[key][k] += v / float64(runs)
				}
			}
		}
		row := []string{scen, proto, strconv.Itoa(speed)}
		for i, m := range metrics {
			mean, ci := meanCI(cols[i])
			row = append(row, fmt.Sprintf("%.3f", mean), fmt.Sprintf("%.3f", ci))
			table.Set(scen, proto, speed, m, mean)
		}
		sw.Write(row)
		msg.INFOln("done", scen, proto, "speed", speed)
		return nil
	}

	for _, p := range protocols {
		for _, v := range speeds {
			if e := do("mobility", p, v); e != nil {
				return e
			}
		}
		if e := do("break", p, 0); e != nil {
			return e
		}
	}
	if e := chart.All(filepath.Join(outDir, "charts"), table, protocols, speeds, series, types); e != nil {
		return e
	}
	if e := timelines(); e != nil {
		return e
	}
	return timers()
}

func timelines() tools.Error {
	for _, c := range []struct{ run, file, title string }{
		{"mobility-%s-v5-s1", "debit_temps_mobilite.png", "Débit UDP en fonction du temps (mobilité 5 m/s) : AODV vs OLSR"},
		{"break-%s-v0-s1", "debit_temps_rupture.png", "Débit UDP en fonction du temps (rupture à 50 s) : AODV vs OLSR"},
	} {
		var files []string
		for _, p := range protocols {
			files = append(files, filepath.Join(outDir, "runs", fmt.Sprintf(c.run, p), "series.csv"))
		}
		if _, err := os.Stat(files[0]); err != nil {
			msg.INFOln("skipping", c.file, "(scenario not run)")
			continue
		}
		if e := chart.Throughput(filepath.Join(outDir, "charts", c.file), c.title, files, protocols); e != nil {
			return e
		}
	}
	return nil
}

func timers() tools.Error {
	cfg := [][2]string{{"2", "5"}, {"0.5", "1"}}
	pdr, kb := make([][]float64, len(cfg)), make([][]float64, len(cfg))
	var names []string
	out, err := os.Create(filepath.Join(outDir, "olsr_timers.csv"))
	if err != nil {
		return tools.NewErrorf(tools.ErrBuildGeneral, "%v", err)
	}
	defer out.Close()
	w := csv.NewWriter(out)
	defer w.Flush()
	w.Write([]string{"hello_s", "tc_s", "speed", "pdr", "ctrl_kbytes"})
	for i, c := range cfg {
		names = append(names, "HELLO "+c[0]+" s / TC "+c[1]+" s")
		for _, v := range speeds {
			var p, b float64
			for seed := 1; seed <= runs; seed++ {
				dir := filepath.Join(outDir, "runs", fmt.Sprintf("timers-%s-v%d-s%d", c[0], v, seed))
				vals, e := run(dir, "olsr", v, seed, false, false, "--hello="+c[0], "--tc="+c[1])
				if e != nil {
					return e
				}
				p += vals[3] / float64(runs)
				b += vals[7] / 1024 / float64(runs)
			}
			pdr[i], kb[i] = append(pdr[i], p), append(kb[i], b)
			w.Write([]string{c[0], c[1], strconv.Itoa(v), fmt.Sprintf("%.3f", p), fmt.Sprintf("%.3f", b)})
		}
		msg.INFOln("done OLSR timers", names[i])
	}
	return chart.Timers(filepath.Join(outDir, "charts"), speeds, names, pdr, kb)
}
