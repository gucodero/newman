// Command bench runs newman's benchmarks, compares them with a previous run
// and keeps their history for bench/index.html.
//
// Usage, from the repository root:
//
//	go run ./bench [flags]
//
// Every run executes `go test -bench` on the runtime package, on bench/app
// (the generated wiring) and on bench/scope (a request scope) with -count
// samples per benchmark, plus a
// second pass of the *Parallel benchmarks with -procs cores. Unless -compare
// is false, it also runs bench/compare, a separate module that wires the same
// graph with other dependency injection libraries, and prints how newman
// compares with them. The samples are
// compared with the base run (by default, the previous one) using the median
// and a Mann-Whitney U test, as benchstat does, and the run is appended to
// bench/results/history.json. bench/results/data.js holds the same history
// for bench/index.html, which can be opened straight from disk.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
)

const (
	modulePath = "github.com/keltam-labs/newman"
	// compareDir holds the module that measures other libraries. Its
	// benchmarks are named <Scenario>/<library>.
	compareDir = "bench/compare"
	// compareSelf is the library name of newman in compareDir.
	compareSelf = "newman"
)

// History is the content of bench/results/history.json.
type History struct {
	Version int   `json:"version"`
	Runs    []Run `json:"runs"`
}

// Run is one execution of the benchmarks.
type Run struct {
	ID        string    `json:"id"`
	Date      time.Time `json:"date"`
	Commit    string    `json:"commit"`
	Dirty     bool      `json:"dirty"`
	Label     string    `json:"label,omitempty"`
	Go        string    `json:"go"`
	OS        string    `json:"os"`
	Arch      string    `json:"arch"`
	CPU       string    `json:"cpu"`
	Count     int       `json:"count"`
	Benchtime string    `json:"benchtime"`
	Results   []Result  `json:"results"`
}

// Result holds the samples of one benchmark in a run.
type Result struct {
	// Pkg is the package path relative to the module ("." for the runtime).
	Pkg  string `json:"pkg"`
	Name string `json:"name"`
	// Procs is GOMAXPROCS while the benchmark ran.
	Procs  int       `json:"procs"`
	Ns     []float64 `json:"ns"`
	Bytes  []float64 `json:"bytes"`
	Allocs []float64 `json:"allocs"`
}

// Key identifies a benchmark across runs.
func (r *Result) Key() string { return fmt.Sprintf("%s %s -%d", r.Pkg, r.Name, r.Procs) }

// Label is the name shown to people.
func (r *Result) Label() string {
	pkg := r.Pkg
	switch pkg {
	case ".":
		pkg = "runtime"
	case compareDir:
		pkg = "comparación"
	}
	label := pkg + " · " + r.Name
	if r.Procs > 1 {
		label += fmt.Sprintf(" (%d CPU)", r.Procs)
	}
	return label
}

// Library returns the scenario and the library of a benchmark of compareDir,
// and ok = false for newman's own benchmarks.
func (r *Result) Library() (scenario, lib string, ok bool) {
	if r.Pkg != compareDir {
		return "", "", false
	}
	scenario, lib, ok = strings.Cut(r.Name, "/")
	return scenario, lib, ok
}

// Ours reports whether the benchmark measures newman, as opposed to another
// library of compareDir. Only these are compared with the base run, so only
// they count as regressions for -fail.
func (r *Result) Ours() bool {
	_, lib, ok := r.Library()
	return !ok || lib == compareSelf
}

type options struct {
	count     int
	benchtime string
	bench     string
	procs     int
	pkgs      string
	compare   bool
	label     string
	base      string
	threshold float64
	alpha     float64
	noSave    bool
	fail      bool
	open      bool
}

func main() {
	var o options
	flag.IntVar(&o.count, "count", 6, "muestras por benchmark (5 o más para que la comparación sea significativa)")
	flag.StringVar(&o.benchtime, "benchtime", "300ms", "duración de cada muestra (-benchtime de go test)")
	flag.StringVar(&o.bench, "bench", ".", "expresión regular de los benchmarks a correr")
	flag.IntVar(&o.procs, "procs", runtime.NumCPU(), "núcleos para los benchmarks *Parallel (0 = no correrlos en paralelo)")
	flag.StringVar(&o.pkgs, "pkgs", ". ./bench/app ./bench/scope", "paquetes, separados por espacios")
	flag.BoolVar(&o.compare, "compare", true, "medir también otras librerías de inyección con el mismo grafo (módulo "+compareDir+")")
	flag.StringVar(&o.label, "label", "", "nota para identificar esta ejecución (p. ej. \"Lazy inlineable\")")
	flag.StringVar(&o.base, "base", "", "ejecución con la que comparar: id, commit o label (por defecto, la anterior)")
	flag.Float64Var(&o.threshold, "threshold", 10, "cambio mínimo, en %, para considerar una mejora o un empeoramiento")
	flag.Float64Var(&o.alpha, "alpha", 0.05, "nivel de significancia de la prueba U de Mann-Whitney")
	flag.BoolVar(&o.noSave, "no-save", false, "comparar sin guardar la ejecución en el historial")
	flag.BoolVar(&o.fail, "fail", false, "terminar con código 1 si algún benchmark empeora (útil en CI)")
	flag.BoolVar(&o.open, "open", false, "abrir bench/index.html al terminar")
	flag.Parse()

	if err := run(o); err != nil {
		fmt.Fprintln(os.Stderr, "bench:", err)
		os.Exit(1)
	}
}

func run(o options) error {
	root, err := moduleRoot()
	if err != nil {
		return err
	}
	resultsDir := filepath.Join(root, "bench", "results")
	history, err := loadHistory(filepath.Join(resultsDir, "history.json"))
	if err != nil {
		return err
	}

	cur := Run{
		Date:      time.Now().UTC().Truncate(time.Second),
		Label:     o.label,
		OS:        runtime.GOOS,
		Arch:      runtime.GOARCH,
		Count:     o.count,
		Benchtime: o.benchtime,
	}
	cur.ID = cur.Date.Format("20060102-150405")
	cur.Commit, cur.Dirty = gitState(root)
	cur.Go = goVersion(root)

	// Each job is one `go test` invocation: compareDir is another module, so
	// it runs from its own directory.
	type job struct {
		dir  string
		pkgs []string
	}
	jobs := []job{{root, strings.Fields(o.pkgs)}}
	names := o.pkgs
	if o.compare {
		jobs = append(jobs, job{filepath.Join(root, filepath.FromSlash(compareDir)), []string{"."}})
		names += " " + compareDir
	}
	fmt.Fprintf(os.Stderr, "Corriendo benchmarks (%d muestras de %s) en %s…\n", o.count, o.benchtime, names)
	samples := map[string]*Result{}
	var order []string
	collect := func(rs []Result) {
		for _, r := range rs {
			k := r.Key()
			if s, ok := samples[k]; ok {
				s.Ns = append(s.Ns, r.Ns...)
				s.Bytes = append(s.Bytes, r.Bytes...)
				s.Allocs = append(s.Allocs, r.Allocs...)
				continue
			}
			rr := r
			samples[k] = &rr
			order = append(order, k)
		}
	}

	for _, j := range jobs {
		rs, cpu, err := goTest(j.dir, o, o.bench, 1, j.pkgs)
		if err != nil {
			return err
		}
		if cpu != "" {
			cur.CPU = cpu
		}
		collect(rs)
		if o.procs > 1 {
			pattern, filter := o.bench, false
			if pattern == "." {
				pattern = "Parallel"
			} else {
				filter = true
			}
			rs, _, err := goTest(j.dir, o, pattern, o.procs, j.pkgs)
			if err != nil {
				return err
			}
			if filter {
				rs = keepParallel(rs)
			}
			collect(rs)
		}
	}
	if len(order) == 0 {
		return errors.New("no se ejecutó ningún benchmark; revisa -bench y -pkgs")
	}
	for _, k := range order {
		cur.Results = append(cur.Results, *samples[k])
	}

	base, baseErr := pickBase(history, o.base)
	fmt.Println()
	regressions := 0
	if baseErr != nil {
		fmt.Println(baseErr)
	} else if base == nil {
		fmt.Println("Primera ejecución: no hay datos anteriores con los que comparar.")
		printRun(cur)
	} else {
		regressions = printComparison(*base, cur, o)
	}
	printLibraries(cur)

	if !o.noSave {
		history.Runs = append(history.Runs, cur)
		if err := saveHistory(resultsDir, history, o); err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, resultsDir)
		fmt.Printf("\nGuardado en %s (%d ejecuciones). Gráficos: bench/index.html\n", rel, len(history.Runs))
	}
	if o.open {
		openBrowser(filepath.Join(root, "bench", "index.html"))
	}
	if o.fail && regressions > 0 {
		return fmt.Errorf("%d benchmark(s) empeoraron", regressions)
	}
	return nil
}

// --- go test ---

var (
	benchLine = regexp.MustCompile(`^Benchmark(\S+)\s+\d+\s+([0-9.e+]+) ns/op(?:\s+([0-9.e+]+) B/op)?(?:\s+([0-9.e+]+) allocs/op)?`)
	procsTail = regexp.MustCompile(`-(\d+)$`)
)

// goTest runs, in dir, the benchmarks matching pattern with GOMAXPROCS procs
// and returns one Result per sample line, printing progress to stderr.
func goTest(dir string, o options, pattern string, procs int, pkgs []string) ([]Result, string, error) {
	args := []string{"test", "-run", "^$", "-bench", pattern, "-benchmem",
		"-count", strconv.Itoa(o.count), "-benchtime", o.benchtime, "-cpu", strconv.Itoa(procs)}
	args = append(args, pkgs...)
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, "", err
	}
	if err := cmd.Start(); err != nil {
		return nil, "", err
	}
	results, cpu, raw := parseBench(out, os.Stderr)
	if err := cmd.Wait(); err != nil {
		return nil, "", fmt.Errorf("go %s: %v\n%s%s", strings.Join(args, " "), err, raw, stderr.String())
	}
	return results, cpu, nil
}

// parseBench reads go test -bench output. progress receives a short line per
// sample; the raw output is returned for error reports.
func parseBench(r io.Reader, progress io.Writer) ([]Result, string, string) {
	var (
		results []Result
		cpu     string
		pkg     = "."
		raw     strings.Builder
	)
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := sc.Text()
		raw.WriteString(line + "\n")
		switch {
		case strings.HasPrefix(line, "pkg: "):
			pkg = relPkg(strings.TrimPrefix(line, "pkg: "))
		case strings.HasPrefix(line, "cpu: "):
			cpu = strings.TrimPrefix(line, "cpu: ")
		default:
			m := benchLine.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			name, procs := m[1], 1
			if t := procsTail.FindStringSubmatch(name); t != nil {
				procs, _ = strconv.Atoi(t[1])
				name = strings.TrimSuffix(name, t[0])
			}
			res := Result{Pkg: pkg, Name: name, Procs: procs, Ns: []float64{parseFloat(m[2])}}
			res.Bytes = []float64{parseFloat(m[3])}
			res.Allocs = []float64{parseFloat(m[4])}
			results = append(results, res)
			if progress != nil {
				fmt.Fprintf(progress, "  %-58s %s\n", res.Label(), formatNs(res.Ns[0]))
			}
		}
	}
	return results, cpu, raw.String()
}

func relPkg(path string) string {
	if path == modulePath {
		return "."
	}
	return strings.TrimPrefix(path, modulePath+"/")
}

func keepParallel(rs []Result) []Result {
	var out []Result
	for _, r := range rs {
		if strings.Contains(r.Name, "Parallel") {
			out = append(out, r)
		}
	}
	return out
}

func parseFloat(s string) float64 {
	v, _ := strconv.ParseFloat(s, 64)
	return v
}

// --- comparison ---

// Verdict of a benchmark against the base run.
type Verdict int

const (
	Same Verdict = iota
	Better
	Worse
	New
)

// Delta compares the samples of a benchmark in two runs.
type Delta struct {
	Base, Cur *Result
	// Change is the relative change of the median ns/op, e.g. -0.12.
	Change  float64
	P       float64
	Verdict Verdict
}

// Compare compares every benchmark of cur with the same one in base.
func Compare(base, cur Run, threshold, alpha float64) []Delta {
	byKey := map[string]*Result{}
	for i := range base.Results {
		byKey[base.Results[i].Key()] = &base.Results[i]
	}
	var out []Delta
	for i := range cur.Results {
		c := &cur.Results[i]
		b, ok := byKey[c.Key()]
		if !ok {
			out = append(out, Delta{Cur: c, Verdict: New, P: 1})
			continue
		}
		d := Delta{Base: b, Cur: c}
		mb, mc := median(b.Ns), median(c.Ns)
		if mb > 0 {
			d.Change = (mc - mb) / mb
		}
		d.P = mannWhitneyP(b.Ns, c.Ns)
		if d.P < alpha && math.Abs(d.Change)*100 >= threshold {
			if d.Change < 0 {
				d.Verdict = Better
			} else {
				d.Verdict = Worse
			}
		}
		out = append(out, d)
	}
	return out
}

func printComparison(base, cur Run, o options) int {
	fmt.Printf("Comparando con %s\n", describeRun(base))
	if base.CPU != cur.CPU || base.Go != cur.Go || base.OS != cur.OS || base.Arch != cur.Arch {
		fmt.Printf("⚠ La base se midió en otro entorno (%s, %s) que esta ejecución (%s, %s): las diferencias pueden deberse a eso.\n",
			base.CPU, base.Go, cur.CPU, cur.Go)
	}
	fmt.Println()
	// The other libraries of compareDir are shown by printLibraries, not here.
	var deltas []Delta
	for _, d := range Compare(base, cur, o.threshold, o.alpha) {
		if d.Cur.Ours() {
			deltas = append(deltas, d)
		}
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "BENCHMARK\tANTES\tAHORA\tCAMBIO\tALLOCS\t")
	counts := map[Verdict]int{}
	for _, d := range deltas {
		counts[d.Verdict]++
		now := formatNs(median(d.Cur.Ns)) + " " + spread(d.Cur.Ns)
		allocs := fmt.Sprintf("%.0f", median(d.Cur.Allocs))
		if d.Verdict == New {
			fmt.Fprintf(tw, "%s\t—\t%s\tnuevo\t%s\t\n", d.Cur.Label(), now, allocs)
			continue
		}
		if a, b := median(d.Base.Allocs), median(d.Cur.Allocs); a != b {
			allocs = fmt.Sprintf("%.0f → %.0f", a, b)
		}
		change := fmt.Sprintf("~ (%+.1f%%, p=%.3f)", d.Change*100, d.P)
		switch d.Verdict {
		case Better:
			change = fmt.Sprintf("▼ %+.1f%% mejora (p=%.3f)", d.Change*100, d.P)
		case Worse:
			change = fmt.Sprintf("▲ %+.1f%% empeora (p=%.3f)", d.Change*100, d.P)
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t\n", d.Cur.Label(), formatNs(median(d.Base.Ns))+" "+spread(d.Base.Ns), now, change, allocs)
	}
	tw.Flush()
	fmt.Printf("\n%d mejoran, %d empeoran, %d sin cambio significativo, %d nuevos (umbral %.0f%%, α=%.2f).\n",
		counts[Better], counts[Worse], counts[Same], counts[New], o.threshold, o.alpha)
	if o.count < 5 {
		fmt.Println("Con menos de 5 muestras la prueba no puede detectar cambios: usa -count 6 o más.")
	}
	return counts[Worse]
}

// printLibraries prints, for every scenario of compareDir, each library next
// to newman, fastest first.
func printLibraries(cur Run) {
	type row struct {
		lib string
		r   *Result
	}
	groups := map[string][]row{}
	var order []string
	for i := range cur.Results {
		r := &cur.Results[i]
		scenario, lib, ok := r.Library()
		// With one core a *Parallel benchmark repeats the sequential one.
		if !ok || (strings.HasSuffix(scenario, "Parallel") && r.Procs == 1) {
			continue
		}
		if r.Procs > 1 {
			scenario += fmt.Sprintf(" (%d CPU)", r.Procs)
		}
		if _, seen := groups[scenario]; !seen {
			order = append(order, scenario)
		}
		groups[scenario] = append(groups[scenario], row{lib, r})
	}
	if len(order) == 0 {
		return
	}
	fmt.Println("\nFrente a otras librerías (mismo grafo; detalles en bench/README.md):")
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "ESCENARIO\tLIBRERÍA\tNS/OP\tALLOCS\tB/OP\tFRENTE A NEWMAN\t")
	for _, scenario := range order {
		rows := groups[scenario]
		sort.SliceStable(rows, func(i, j int) bool { return median(rows[i].r.Ns) < median(rows[j].r.Ns) })
		self := 0.0
		for _, rw := range rows {
			if rw.lib == compareSelf {
				self = median(rw.r.Ns)
			}
		}
		for i, rw := range rows {
			name := ""
			if i == 0 {
				name = scenario
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%.0f\t%.0f\t%s\t\n", name, rw.lib, formatNs(median(rw.r.Ns)),
				median(rw.r.Allocs), median(rw.r.Bytes), relative(median(rw.r.Ns), self, rw.lib == compareSelf))
		}
	}
	tw.Flush()
}

// relative describes ns against newman's ns.
func relative(ns, self float64, isSelf bool) string {
	switch {
	case isSelf:
		return "—"
	case self <= 0 || ns <= 0:
		return "?"
	case ns >= self:
		return fmt.Sprintf("%s más lento", times(ns/self))
	default:
		return fmt.Sprintf("%s más rápido", times(self/ns))
	}
}

func times(x float64) string {
	if x < 10 {
		return fmt.Sprintf("%.1f×", x)
	}
	return fmt.Sprintf("%.0f×", x)
}

func printRun(cur Run) {
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "BENCHMARK\tNS/OP\tB/OP\tALLOCS\t")
	for _, r := range cur.Results {
		fmt.Fprintf(tw, "%s\t%s %s\t%.0f\t%.0f\t\n", r.Label(), formatNs(median(r.Ns)), spread(r.Ns), median(r.Bytes), median(r.Allocs))
	}
	tw.Flush()
}

func describeRun(r Run) string {
	s := r.Date.Local().Format("2006-01-02 15:04") + " · " + r.Commit
	if r.Dirty {
		s += " (con cambios sin commitear)"
	}
	if r.Label != "" {
		s += " · " + r.Label
	}
	return s
}

// pickBase returns the run to compare with: the one matching sel, or the last
// one when sel is empty. A nil run means there is no history yet.
func pickBase(h *History, sel string) (*Run, error) {
	if len(h.Runs) == 0 {
		return nil, nil
	}
	if sel == "" {
		return &h.Runs[len(h.Runs)-1], nil
	}
	for i := len(h.Runs) - 1; i >= 0; i-- {
		r := &h.Runs[i]
		if r.ID == sel || r.Label == sel || (len(sel) >= 4 && strings.HasPrefix(r.Commit, sel)) {
			return r, nil
		}
	}
	return nil, fmt.Errorf("no hay ninguna ejecución con id, commit o label %q", sel)
}

// --- statistics ---

func median(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	if n := len(s); n%2 == 1 {
		return s[n/2]
	} else {
		return (s[n/2-1] + s[n/2]) / 2
	}
}

// spread is the largest deviation from the median, as benchstat shows it.
func spread(xs []float64) string {
	m := median(xs)
	if m == 0 || len(xs) < 2 {
		return ""
	}
	dev := 0.0
	for _, x := range xs {
		dev = math.Max(dev, math.Abs(x-m)/m)
	}
	return fmt.Sprintf("±%.0f%%", dev*100)
}

// mannWhitneyP returns the two-sided p-value of the Mann-Whitney U test, with
// the normal approximation corrected for ties and continuity.
func mannWhitneyP(a, b []float64) float64 {
	n1, n2 := len(a), len(b)
	if n1 == 0 || n2 == 0 {
		return 1
	}
	type obs struct {
		v     float64
		fromA bool
	}
	all := make([]obs, 0, n1+n2)
	for _, v := range a {
		all = append(all, obs{v, true})
	}
	for _, v := range b {
		all = append(all, obs{v, false})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].v < all[j].v })
	n := float64(n1 + n2)
	rankA, ties := 0.0, 0.0
	for i := 0; i < len(all); {
		j := i
		for j < len(all) && all[j].v == all[i].v {
			j++
		}
		rank := float64(i+j+1) / 2 // average of ranks i+1..j
		t := float64(j - i)
		ties += t*t*t - t
		for k := i; k < j; k++ {
			if all[k].fromA {
				rankA += rank
			}
		}
		i = j
	}
	u1 := rankA - float64(n1*(n1+1))/2
	u := math.Min(u1, float64(n1*n2)-u1)
	mu := float64(n1*n2) / 2
	sigma := math.Sqrt(float64(n1*n2) / 12 * ((n + 1) - ties/(n*(n-1))))
	if sigma == 0 {
		return 1
	}
	z := (u - mu + 0.5) / sigma
	return math.Min(1, math.Erfc(-z/math.Sqrt2))
}

func formatNs(ns float64) string {
	switch {
	case ns < 10:
		return fmt.Sprintf("%.2f ns", ns)
	case ns < 1000:
		return fmt.Sprintf("%.1f ns", ns)
	case ns < 1e6:
		return fmt.Sprintf("%.2f µs", ns/1e3)
	default:
		return fmt.Sprintf("%.2f ms", ns/1e6)
	}
}

// --- storage ---

func loadHistory(path string) (*History, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return &History{Version: 1}, nil
	}
	if err != nil {
		return nil, err
	}
	var h History
	if err := json.Unmarshal(data, &h); err != nil {
		return nil, fmt.Errorf("leyendo %s: %w", path, err)
	}
	return &h, nil
}

// saveHistory writes history.json and data.js, the copy that index.html loads
// with a <script> tag so it also works when opened from disk.
func saveHistory(dir string, h *History, o options) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(h, "", "  ")
	if err != nil {
		return err
	}
	if err := writeAtomic(filepath.Join(dir, "history.json"), append(data, '\n')); err != nil {
		return err
	}
	compact, err := json.Marshal(struct {
		*History
		Threshold float64 `json:"threshold"`
		Alpha     float64 `json:"alpha"`
	}{h, o.threshold, o.alpha})
	if err != nil {
		return err
	}
	js := "// Generado por `go run ./bench`. No editar: es una copia de history.json para bench/index.html.\n" +
		"window.NEWMAN_BENCH = " + string(compact) + ";\n"
	return writeAtomic(filepath.Join(dir, "data.js"), []byte(js))
}

func writeAtomic(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// --- environment ---

func moduleRoot() (string, error) {
	out, err := exec.Command("go", "env", "GOMOD").Output()
	if err != nil {
		return "", fmt.Errorf("go env GOMOD: %w", err)
	}
	gomod := strings.TrimSpace(string(out))
	if gomod == "" || gomod == os.DevNull {
		return "", errors.New("ejecuta el comando dentro del módulo de newman")
	}
	data, err := os.ReadFile(gomod)
	if err != nil {
		return "", err
	}
	if !bytes.Contains(data, []byte("module "+modulePath+"\n")) {
		return "", fmt.Errorf("%s no es el módulo %s", gomod, modulePath)
	}
	return filepath.Dir(gomod), nil
}

// gitState returns the short commit and whether there are uncommitted changes
// outside bench/results (the history itself always changes).
func gitState(root string) (string, bool) {
	out, err := exec.Command("git", "-C", root, "rev-parse", "--short", "HEAD").Output()
	if err != nil {
		return "sin-git", false
	}
	status, _ := exec.Command("git", "-C", root, "status", "--porcelain", "--", ".", ":(exclude)bench/results").Output()
	return strings.TrimSpace(string(out)), len(bytes.TrimSpace(status)) > 0
}

func goVersion(root string) string {
	cmd := exec.Command("go", "env", "GOVERSION")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return runtime.Version()
	}
	return strings.TrimSpace(string(out))
}

func openBrowser(path string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", path)
	case "windows":
		cmd = exec.Command("cmd", "/c", "start", "", path)
	default:
		cmd = exec.Command("xdg-open", path)
	}
	_ = cmd.Start()
}
