package build

import (
	"fmt"
	"maps"
	"nsgo/chart"
	"nsgo/flags"
	"nsgo/msg"
	"nsgo/tools"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

var paramKeys = []string{"tcprate", "udprate", "btlrate", "tcpdelay", "udpdelay", "btldelay"}

var defaultParams = map[string]string{
	"tcprate":  "100Mbps",
	"udprate":  "4Mbps",
	"btlrate":  "5Mbps",
	"tcpdelay": "2ms",
	"udpdelay": "2ms",
	"btldelay": "10ms",
}

var validModes = []string{"DropTail", "RED", "CoDel"}

type Sweep struct {
	Key    string
	Values []string
}

type Config struct {
	File   string
	Mode   string 
	Out    string 
	Jobs   int
	Base   map[string]string
	Sweeps []Sweep
}

type Case struct {
	Label  string
	Params map[string]string
	Dir    string
}

var Conf Config

var ns3Bin, ns3Dir string
var Cases []Case
var ConfigFile string
var Success string = "build and run succeeded"
var Testing bool

func isParam(key string) bool {
	for _, k := range paramKeys {
		if k == key {
			return true
		}
	}
	return false
}

func Init() tools.Error {
	var mode, out, ns3Override string
	var jobs int

	flags.DescTool("nsgo is a go tool to run ns3 files and retreive the results:\n\t nsgo <file> -conf=<parameters file> [options]\n")
	flags.StringVar(&ConfigFile, "conf", "", "parameters file describing the runs")
	flags.StringVar(&mode, "mode", "", "override the queue discipline: DropTail, RED or CoDel")
	flags.IntVar(&jobs, "jobs", 0, "override the max number of simulations running at once")
	flags.StringVar(&out, "out", "", "override the output directory")
	flags.StringVar(&ns3Override, "ns3", "", "path to the ns3 script (default: ns3 found in PATH)")

	err := flags.Catch()
	help := flags.UseHelp()
	if help != nil {
		return help
	}
	if err != nil {
		return tools.NewErrorf(err.Code(), "Parsing flags: %v", err)
	}

	if ConfigFile == "" {
		return tools.NewErrorf(tools.ErrBuildGeneral, "no parameters file provided, use -conf=<file>")
	}
	raw, rerr := os.ReadFile(ConfigFile)
	if rerr != nil {
		return tools.NewErrorf(tools.ErrFileNotFound, "could not read parameters file: %v", rerr)
	}
	if perr := parseConf(string(raw)); perr != nil {
		return perr
	}

	if len(flags.Args) > 0 {
		Conf.File = flags.Args[0]
	}
	if mode != "" {
		Conf.Mode = mode
	}
	if jobs > 0 {
		Conf.Jobs = jobs
	}
	if out != "" {
		Conf.Out = out
	}

	if verr := validate(); verr != nil {
		return verr
	}

	if lerr := locateNS3(ns3Override); lerr != nil {
		return lerr
	}

	abs, aerr := filepath.Abs(Conf.Out)
	if aerr != nil {
		return tools.NewErrorf(tools.ErrBuildGeneral, "could not get absolute path for output directory: %v", aerr)
	}
	Conf.Out = abs

	Cases = Conf.cases()
	Testing = len(Cases) > 1
	return nil
}

func locateNS3(override string) tools.Error {
	found := override
	if found == "" {
		p, err := exec.LookPath("ns3")
		if err != nil {
			return tools.NewErrorf(tools.ErrBuildGeneral, "ns3 not found in PATH (use -ns3=<path> to point at it): %v", err)
		}
		found = p
	}
	real, err := filepath.EvalSymlinks(found)
	if err != nil {
		return tools.NewErrorf(tools.ErrBuildGeneral, "could not resolve %s: %v", found, err)
	}
	real, err = filepath.Abs(real)
	if err != nil {
		return tools.NewErrorf(tools.ErrBuildGeneral, "could not resolve %s: %v", found, err)
	}
	ns3Bin = real
	ns3Dir = filepath.Dir(real)

	prog := filepath.Join(ns3Dir, Conf.File)
	_, errCC := os.Stat(prog + ".cc")
	_, errDir := os.Stat(prog)
	if errCC != nil && errDir != nil {
		return tools.NewErrorf(tools.ErrBuildGeneral, "program \"%s\" not found in %s: copy the .cc file into its scratch directory", Conf.File, ns3Dir)
	}
	msg.INFOln("Using ns3 at", ns3Bin)
	return nil
}

func parseConf(raw string) tools.Error {
	Conf = Config{
		Mode: "RED",
		Out:  "traces",
		Jobs: 3,
		Base: maps.Clone(defaultParams),
	}
	seen := map[string]bool{}
	for _, line := range tools.Skipnl(raw + "\n") {
		key, val, err := tools.Treatline(line)
		if err != nil {
			return tools.NewErrorf(tools.ErrBuildGeneral, "parameters file, \"%s\": %v", line, err)
		}
		if val == "" {
			return tools.NewErrorf(tools.ErrBuildGeneral, "parameters file, \"%s\": empty value for \"%s\"", line, key)
		}
		if seen[key] {
			return tools.NewErrorf(tools.ErrBuildGeneral, "parameters file: \"%s\" present twice", key)
		}
		seen[key] = true

		switch {
		case key == "file":
			Conf.File = val
		case key == "mode":
			Conf.Mode = val
		case key == "out":
			Conf.Out = val
		case key == "jobs":
			n, e := strconv.Atoi(val)
			if e != nil || n < 1 {
				return tools.NewErrorf(tools.ErrBuildGeneral, "parameters file: \"jobs\" must be a positive integer, got \"%s\"", val)
			}
			Conf.Jobs = n
		case isParam(key):
			Conf.Base[key] = val
		case strings.HasPrefix(key, "sweep_") && isParam(strings.TrimPrefix(key, "sweep_")):
			var values []string
			for _, v := range strings.Split(val, ",") {
				if v != "" {
					values = append(values, v)
				}
			}
			if len(values) == 0 {
				return tools.NewErrorf(tools.ErrBuildGeneral, "parameters file: \"%s\" has no values", key)
			}
			Conf.Sweeps = append(Conf.Sweeps, Sweep{Key: strings.TrimPrefix(key, "sweep_"), Values: values})
		default:
			return tools.NewErrorf(tools.ErrBuildGeneral, "parameters file, \"%s\": unknown parameter \"%s\"", line, key)
		}
	}
	return nil
}

func validate() tools.Error {
	if Conf.File == "" {
		return tools.NewErrorf(tools.ErrBuildGeneral, "no ns3 program given: pass it as an argument or set \"file\" in the parameters file")
	}
	ok := false
	for _, m := range validModes {
		if m == Conf.Mode {
			ok = true
		}
	}
	if !ok {
		return tools.NewErrorf(tools.ErrBuildGeneral, "unknown mode \"%s\", use one of %s", Conf.Mode, strings.Join(validModes, ", "))
	}
	return nil
}

func (c Config) cases() []Case {
	mk := func(label string, p map[string]string) Case {
		return Case{Label: label, Params: p, Dir: filepath.Join(c.Out, c.Mode, label)}
	}
	if len(c.Sweeps) == 0 {
		return []Case{mk("baseline", maps.Clone(c.Base))}
	}
	var out []Case
	for _, s := range c.Sweeps {
		for _, v := range s.Values {
			p := maps.Clone(c.Base)
			p[s.Key] = v
			out = append(out, mk(s.Key+"-"+v, p))
		}
	}
	return out
}

func (c Case) args() string {
	parts := []string{
		Conf.File,
		"--qdisc=" + Conf.Mode,
		"--label=" + c.Label,
		"--outdir=" + c.Dir,
	}
	for _, k := range paramKeys {
		parts = append(parts, "--"+k+"="+c.Params[k])
	}
	return strings.Join(parts, " ")
}

func runCase(c Case) tools.Error {
	if err := tools.PurgeDir(c.Dir); err != nil {
		return err
	}
	if err := tools.Mkdir(c.Dir); err != nil {
		return err
	}
	logPath := filepath.Join(c.Dir, "run.log")
	logf, e := os.Create(logPath)
	if e != nil {
		return tools.NewErrorf(tools.ErrBuildGeneral, "could not create %s: %v", logPath, e)
	}
	defer logf.Close()

	cmd := exec.Command(ns3Bin, "run", "--no-build", c.args())
	cmd.Dir = ns3Dir
	cmd.Stdout = logf
	cmd.Stderr = logf
	if e := cmd.Run(); e != nil {
		return tools.NewErrorf(tools.ErrBuildGeneral, "run %s failed: %v (see %s)", c.Label, e, logPath)
	}
	return nil
}

func runAll() tools.Error {

	msg.INFOln(fmt.Sprintf("Running %d simulation(s), %d at a time, mode %s", len(Cases), Conf.Jobs, Conf.Mode))

	sem := make(chan struct{}, Conf.Jobs)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var failed []string

	for _, c := range Cases {
		sem <- struct{}{}
		wg.Add(1)
		go func(c Case) {
			defer wg.Done()
			defer func() { <-sem }()
			msg.INFOln("Starting", c.Label)
			if err := runCase(c); err != nil {
				msg.ERRORln(err)
				mu.Lock()
				failed = append(failed, c.Label)
				mu.Unlock()
				return
			}
			msg.INFOln("Finished", c.Label)
		}(c)
	}
	wg.Wait()

	if len(failed) > 0 {
		return tools.NewErrorf(tools.ErrBuildGeneral, "%d run(s) failed: %s", len(failed), strings.Join(failed, ", "))
	}

	results := make([]chart.Result, 0, len(Cases))
	for _, c := range Cases {
		r, err := chart.LoadResult(filepath.Join(c.Dir, "results.json"))
		if err != nil {
			return err
		}
		results = append(results, r)
	}

	chart.PrintTable(results)
	return chart.Compare(results, filepath.Join(Conf.Out, "pictures"))
}

func Build() tools.Error { return runAll() }

func Tests() tools.Error { return runAll() }
