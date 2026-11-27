package chart

import (
	"encoding/json"
	"fmt"
	"nsgo/msg"
	"nsgo/tools"
	"os"
	"path/filepath"

	"github.com/go-analyze/charts"
)

const (
	tcpPort = 9
	udpPort = 10
)

var trafficNames = []string{"TCP", "UDP"}

type Flow struct {
	FlowID          int     `json:"id"`
	Protocol        int     `json:"proto"`
	Source          string  `json:"src"`
	SourcePort      int     `json:"src_port"`
	Destination     string  `json:"dst"`
	DestinationPort int     `json:"dst_port"`
	TxPackets       uint64  `json:"tx"`
	RxPackets       uint64  `json:"rx"`
	LostPackets     uint64  `json:"lost"`
	LossPercent     float64 `json:"loss_pct"`
	RxBytes         uint64  `json:"rx_bytes"`
	ThroughputMbps  float64 `json:"mbps"`
	MeanDelayMs     float64 `json:"delay_ms"`
	MeanJitterMs    float64 `json:"jitter_ms"`
}

type Result struct {
	Run     string            `json:"label"`
	Mode    string            `json:"qdisc"`
	SimTime float64           `json:"duration"`
	Params  map[string]string `json:"params"`
	Flows   []Flow            `json:"flows"`
}

type Summary struct {
	Throughput float64
	Delay      float64
	Loss       float64
	Jitter     float64
}

func LoadResult(path string) (Result, tools.Error) {
	var r Result
	data, err := os.ReadFile(path)
	if err != nil {
		return r, tools.NewErrorf(tools.ErrChartGeneral, "reading %s: %v", path, err)
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return r, tools.NewErrorf(tools.ErrChartGeneral, "parsing %s: %v", path, err)
	}
	return r, nil
}

func summarize(r Result) map[string]Summary {
	type acc struct {
		tx, rx, lost uint64
		thr          float64
		delaySum     float64
		jitterSum    float64
		jitterN      uint64
	}
	accs := map[string]*acc{"TCP": {}, "UDP": {}}

	for _, f := range r.Flows {
		var a *acc
		switch f.DestinationPort {
		case tcpPort:
			a = accs["TCP"]
		case udpPort:
			a = accs["UDP"]
		default:
			continue
		}
		a.tx += f.TxPackets
		a.rx += f.RxPackets
		a.lost += f.LostPackets
		a.thr += f.ThroughputMbps
		a.delaySum += f.MeanDelayMs * float64(f.RxPackets)
		if f.RxPackets > 1 {
			a.jitterSum += f.MeanJitterMs * float64(f.RxPackets-1)
			a.jitterN += f.RxPackets - 1
		}
	}

	out := map[string]Summary{}
	for name, a := range accs {
		s := Summary{Throughput: a.thr}
		if a.tx > 0 {
			s.Loss = 100 * float64(a.lost) / float64(a.tx)
		}
		if a.rx > 0 {
			s.Delay = a.delaySum / float64(a.rx)
		}
		if a.jitterN > 0 {
			s.Jitter = a.jitterSum / float64(a.jitterN)
		}
		out[name] = s
	}
	return out
}

func PrintTable(results []Result) {
	fmt.Printf("\n%-16s %-4s %12s %12s %10s %12s\n", "run", "type", "Mbps", "delay (ms)", "loss (%)", "jitter (ms)")
	for _, r := range results {
		sum := summarize(r)
		for _, t := range trafficNames {
			s := sum[t]
			fmt.Printf("%-16s %-4s %12.3f %12.3f %10.3f %12.3f\n", r.Run, t, s.Throughput, s.Delay, s.Loss, s.Jitter)
		}
	}
	fmt.Println()
}

var metrics = []struct {
	file  string
	title string
	get   func(Summary) float64
}{
	{"throughput", "Throughput (Mbps)", func(s Summary) float64 { return s.Throughput }},
	{"delay", "Mean delay (ms)", func(s Summary) float64 { return s.Delay }},
	{"loss", "Packet loss (%)", func(s Summary) float64 { return s.Loss }},
	{"jitter", "Mean jitter (ms)", func(s Summary) float64 { return s.Jitter }},
}

func Compare(results []Result, dest string) tools.Error {
	if len(results) == 0 {
		return tools.NewErrorf(tools.ErrChartGeneral, "no results to chart")
	}
	if err := tools.Mkdir(dest); err != nil {
		return err
	}

	labels := make([]string, len(results))
	sums := make([]map[string]Summary, len(results))
	for i, r := range results {
		labels[i] = r.Run
		sums[i] = summarize(r)
	}

	prefix := results[0].Mode
	for _, m := range metrics {
		values := make([][]float64, len(trafficNames))
		for t, name := range trafficNames {
			values[t] = make([]float64, len(results))
			for i := range results {
				values[t][i] = m.get(sums[i][name])
			}
		}
		file := filepath.Join(dest, prefix+"-"+m.file+".png")
		if err := renderBars(file, prefix+": "+m.title, m.title, values, trafficNames, labels); err != nil {
			return err
		}
	}

	msg.SUCCESSln("Charts generated in", dest)
	return nil
}

func renderBars(filename, title, yLabel string, values [][]float64, seriesNames []string, xLabels []string) tools.Error {
	opt := charts.NewBarChartOptionWithData(values)
	opt.Title = charts.TitleOption{Text: title}
	// opt.XAxis = charts.XAxisOption{Labels: xLabels}
	// opt.YAxis = []charts.YAxisOption{{Title: yLabel}}
	opt.Legend = charts.LegendOption{SeriesNames: seriesNames}

	p := charts.NewPainter(charts.PainterOptions{
		Width:  1400,
		Height: 600,
	})

	if err := p.BarChart(opt); err != nil {
		return tools.NewErrorf(tools.ErrChartGeneral, "rendering %s: %v", filename, err)
	}

	buf, err := p.Bytes()
	if err != nil {
		return tools.NewErrorf(tools.ErrChartGeneral, "rendering %s: %v", filename, err)
	}

	if err := os.WriteFile(filename, buf, 0644); err != nil {
		return tools.NewErrorf(tools.ErrChartGeneral, "writing %s: %v", filename, err)
	}
	return nil
}
