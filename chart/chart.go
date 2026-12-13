// Package chart dessine les graphes comparatifs AODV / OLSR.
package chart

import (
	"encoding/csv"
	"fmt"
	"nsgo/msg"
	"nsgo/tools"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/go-analyze/charts"
)

type Table map[string]float64

func key(scen, proto string, speed int, metric string) string {
	return fmt.Sprintf("%s/%s/%d/%s", scen, proto, speed, metric)
}

func (t Table) Set(scen, proto string, speed int, metric string, v float64) {
	t[key(scen, proto, speed, metric)] = v
}

func readCSV(path string) ([][]string, tools.Error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, tools.NewErrorf(tools.ErrChartGeneral, "opening %s: %v", path, err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil || len(rows) == 0 {
		return nil, tools.NewErrorf(tools.ErrChartGeneral, "reading %s: %v", path, err)
	}
	return rows[1:], nil
}

// ReadSeries retourne le nombre de paquets reçus par seconde.
func ReadSeries(path string) ([]float64, tools.Error) {
	rows, e := readCSV(path)
	if e != nil {
		return nil, e
	}
	out := make([]float64, len(rows))
	for i, r := range rows {
		out[i], _ = strconv.ParseFloat(r[2], 64)
	}
	return out, nil
}

// ReadCounts retourne le nombre de messages de routage par type.
func ReadCounts(path string) (map[string]float64, tools.Error) {
	rows, e := readCSV(path)
	if e != nil {
		return nil, e
	}
	out := map[string]float64{}
	for _, r := range rows {
		out[r[0]], _ = strconv.ParseFloat(r[1], 64)
	}
	return out, nil
}

func save(path string, p *charts.Painter, err error) tools.Error {
	if err != nil {
		return tools.NewErrorf(tools.ErrChartGeneral, "rendering %s: %v", path, err)
	}
	buf, err := p.Bytes()
	if err != nil {
		return tools.NewErrorf(tools.ErrChartGeneral, "rendering %s: %v", path, err)
	}
	if err := os.WriteFile(path, buf, 0644); err != nil {
		return tools.NewErrorf(tools.ErrChartGeneral, "writing %s: %v", path, err)
	}
	return nil
}

func painter() *charts.Painter {
	return charts.NewPainter(charts.PainterOptions{OutputFormat: charts.ChartOutputPNG, Width: 1200, Height: 600})
}

func bars(path, title string, labels, names []string, values [][]float64) tools.Error {
	opt := charts.NewBarChartOptionWithData(values)
	opt.Theme = charts.GetTheme(charts.ThemeLight)
	opt.Title = charts.TitleOption{Text: title}
	opt.XAxis.Labels = labels
	opt.Legend = charts.LegendOption{SeriesNames: names, Offset: charts.OffsetRight}
	p := painter()
	err := p.BarChart(opt)
	return save(path, p, err)
}

func lines(path, title string, labels, names []string, values [][]float64) tools.Error {
	opt := charts.NewLineChartOptionWithData(values)
	opt.Theme = charts.GetTheme(charts.ThemeLight)
	opt.Title = charts.TitleOption{Text: title}
	opt.XAxis.Labels = labels
	opt.Legend = charts.LegendOption{SeriesNames: names, Offset: charts.OffsetRight}
	opt.Symbol = charts.SymbolNone
	p := painter()
	err := p.LineChart(opt)
	return save(path, p, err)
}

// All genere tous les graphes dans dir.
func All(dir string, t Table, protocols []string, speeds []int,
	series map[string][]float64, types map[string]map[string]float64) tools.Error {
	var names, speedLabels []string
	for _, p := range protocols {
		names = append(names, strings.ToUpper(p))
	}
	for _, v := range speeds {
		speedLabels = append(speedLabels, fmt.Sprintf("%d m/s", v))
	}
	for _, c := range []struct {
		metric, title string
		scale         float64
	}{
		{"pdr", "PDR (%) selon la vitesse", 1},
		{"path_pct", "Temps avec un chemin physique 0-9 (%)", 1},
		{"throughput_kbps", "Débit utile (kbit/s) selon la vitesse", 1},
		{"delay_ms", "Délai moyen de bout en bout (ms)", 1},
		{"lost", "Paquets de données perdus", 1},
		{"ctrl_bytes", "Overhead de routage (Ko sur 100 s)", 1.0 / 1024},
		{"nrl", "Charge normalisée (paquets de contrôle / paquet livré)", 1},
	} {
		var values [][]float64
		for _, p := range protocols {
			var row []float64
			for _, v := range speeds {
				row = append(row, t[key("mobility", p, v, c.metric)]*c.scale)
			}
			values = append(values, row)
		}
		if e := bars(dir+"/"+c.metric+".png", c.title, speedLabels, names, values); e != nil {
			return e
		}
	}

	var secs []string
	for i := 0; i < 100; i++ {
		secs = append(secs, strconv.Itoa(i))
	}
	var values [][]float64
	for _, p := range protocols {
		values = append(values, series["break/"+p])
	}
	if e := lines(dir+"/break_timeline.png",
		"Rupture à t=50 s : paquets reçus par seconde", secs, names, values); e != nil {
		return e
	}

	// repartition des messages de controle (scenarios statique et rupture)
	for _, p := range protocols {
		set := map[string]bool{}
		for _, s := range []string{"mobility/" + p, "break/" + p} {
			for k := range types[s] {
				set[k] = true
			}
		}
		var labels []string
		for k := range set {
			labels = append(labels, k)
		}
		sort.Strings(labels)
		var a, b []float64
		for _, k := range labels {
			a = append(a, types["mobility/"+p][k])
			b = append(b, types["break/"+p][k])
		}
		if e := bars(dir+"/messages_"+p+".png", "Messages "+strings.ToUpper(p)+" émis (moyenne)",
			labels, []string{"Statique", "Rupture"}, [][]float64{a, b}); e != nil {
			return e
		}
	}
	msg.SUCCESSln("charts generated in", dir)
	return nil
}

// Timers compare deux reglages des intervalles OLSR.
func Timers(dir string, speeds []int, names []string, pdr, kb [][]float64) tools.Error {
	var labels []string
	for _, v := range speeds {
		labels = append(labels, fmt.Sprintf("%d m/s", v))
	}
	if e := bars(dir+"/olsr_timers_pdr.png", "OLSR : PDR (%) selon les intervalles", labels, names, pdr); e != nil {
		return e
	}
	return bars(dir+"/olsr_timers_overhead.png", "OLSR : overhead (Ko) selon les intervalles", labels, names, kb)
}

// Throughput trace le debit UDP (Mbit/s) seconde par seconde, a partir des
// fichiers series.csv d'une simulation par protocole (paquets recus x 512 octets).
func Throughput(path, title string, seriesFiles, protocols []string) tools.Error {
	var values [][]float64
	var names []string
	for i, f := range seriesFiles {
		pkts, e := ReadSeries(f)
		if e != nil {
			return e
		}
		for j := range pkts {
			pkts[j] *= 512 * 8 / 1e6
		}
		values = append(values, pkts)
		if protocols[i] == "aodv" {
			names = append(names, "AODV (Réactif)")
		} else {
			names = append(names, "OLSR (Proactif)")
		}
	}
	var secs []string
	for i := range values[0] {
		secs = append(secs, strconv.Itoa(i))
	}
	opt := charts.NewLineChartOptionWithData(values)
	opt.Theme = charts.GetTheme(charts.ThemeLight).WithSeriesColors([]charts.Color{charts.ColorRed, charts.ColorBlue})
	opt.Title = charts.TitleOption{Text: title}
	opt.XAxis.Labels = secs
	opt.XAxis.Title = "Temps (secondes)"
	opt.XAxis.LabelCount = 11
	opt.YAxis = []charts.YAxisOption{{Title: "Débit (Mbps)", Min: charts.Ptr(0.0), Max: charts.Ptr(0.1)}}
	opt.Legend = charts.LegendOption{SeriesNames: names, Offset: charts.OffsetRight}
	opt.Symbol = charts.SymbolNone
	opt.LineStrokeWidth = 2.5
	p := painter()
	err := p.LineChart(opt)
	return save(path, p, err)
}
