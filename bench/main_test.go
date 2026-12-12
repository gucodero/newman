package main

import (
	"math"
	"strings"
	"testing"
)

const sampleOutput = `goos: darwin
goarch: arm64
pkg: github.com/keltam-labs/newman
cpu: Apple M5 Pro
BenchmarkLazyGet         	78521356	         1.503 ns/op	       0 B/op	       0 allocs/op
BenchmarkLazyGetParallel-18   	1000000000	         0.1180 ns/op	       0 B/op	       0 allocs/op
BenchmarkResolveFactory 	 5115633	        23.40 ns/op	       8 B/op	       1 allocs/op
PASS
ok  	github.com/keltam-labs/newman	3.1s
pkg: github.com/keltam-labs/newman/bench/app
cpu: Apple M5 Pro
BenchmarkRunApp	 1748128	        67.44 ns/op	     168 B/op	       7 allocs/op
PASS
`

func TestParseBench(t *testing.T) {
	rs, cpu, _ := parseBench(strings.NewReader(sampleOutput), nil)
	if cpu != "Apple M5 Pro" {
		t.Errorf("cpu = %q", cpu)
	}
	want := []string{". LazyGet -1", ". LazyGetParallel -18", ". ResolveFactory -1", "bench/app RunApp -1"}
	if len(rs) != len(want) {
		t.Fatalf("got %d results, want %d", len(rs), len(want))
	}
	for i, r := range rs {
		if r.Key() != want[i] {
			t.Errorf("result %d: key %q, want %q", i, r.Key(), want[i])
		}
	}
	if r := rs[3]; r.Ns[0] != 67.44 || r.Bytes[0] != 168 || r.Allocs[0] != 7 {
		t.Errorf("RunApp parsed as %+v", r)
	}
	if got := rs[1].Label(); got != "runtime · LazyGetParallel (18 CPU)" {
		t.Errorf("label = %q", got)
	}
}

func TestMannWhitney(t *testing.T) {
	a := []float64{10, 11, 10.5, 10.2, 10.8, 10.1}
	b := []float64{12, 12.5, 12.2, 12.9, 12.1, 12.4}
	if p := mannWhitneyP(a, b); p > 0.01 {
		t.Errorf("fully separated samples: p = %.4f, want < 0.01", p)
	}
	c := []float64{10.1, 10.9, 10.4, 10.3, 10.7, 10.0}
	if p := mannWhitneyP(a, c); p < 0.5 {
		t.Errorf("overlapping samples: p = %.4f, want >= 0.5", p)
	}
	if p := mannWhitneyP([]float64{1, 1, 1}, []float64{1, 1, 1}); p != 1 {
		t.Errorf("identical samples: p = %.4f, want 1", p)
	}
}

func TestCompare(t *testing.T) {
	samples := func(v float64) []float64 {
		return []float64{v, v * 1.01, v * 0.99, v * 1.005, v * 0.995, v * 1.002}
	}
	base := Run{Results: []Result{
		{Pkg: ".", Name: "Faster", Procs: 1, Ns: samples(100)},
		{Pkg: ".", Name: "Slower", Procs: 1, Ns: samples(100)},
		{Pkg: ".", Name: "Noise", Procs: 1, Ns: samples(100)},
	}}
	cur := Run{Results: []Result{
		{Pkg: ".", Name: "Faster", Procs: 1, Ns: samples(80)},
		{Pkg: ".", Name: "Slower", Procs: 1, Ns: samples(120)},
		{Pkg: ".", Name: "Noise", Procs: 1, Ns: samples(101)},
		{Pkg: ".", Name: "Added", Procs: 1, Ns: samples(5)},
	}}
	want := []Verdict{Better, Worse, Same, New}
	for i, d := range Compare(base, cur, 5, 0.05) {
		if d.Verdict != want[i] {
			t.Errorf("%s: verdict %d, want %d (change %.3f, p %.4f)", d.Cur.Name, d.Verdict, want[i], d.Change, d.P)
		}
	}
	if d := Compare(base, cur, 5, 0.05)[0]; math.Abs(d.Change+0.2) > 1e-9 {
		t.Errorf("Faster change = %f, want -0.2", d.Change)
	}
}

func TestLibrary(t *testing.T) {
	tests := []struct {
		r        Result
		scenario string
		lib      string
		ok, ours bool
	}{
		{Result{Pkg: compareDir, Name: "ColdStart/dig"}, "ColdStart", "dig", true, false},
		{Result{Pkg: compareDir, Name: "Request/newman"}, "Request", "newman", true, true},
		{Result{Pkg: ".", Name: "LazyGet"}, "", "", false, true},
		{Result{Pkg: "bench/app", Name: "RunApp"}, "", "", false, true},
	}
	for _, tt := range tests {
		scenario, lib, ok := tt.r.Library()
		if scenario != tt.scenario || lib != tt.lib || ok != tt.ok || tt.r.Ours() != tt.ours {
			t.Errorf("%s %s: got (%q, %q, %v, ours %v)", tt.r.Pkg, tt.r.Name, scenario, lib, ok, tt.r.Ours())
		}
	}
	if got := (&Result{Pkg: compareDir, Name: "Request/do", Procs: 18}).Label(); got != "comparación · Request/do (18 CPU)" {
		t.Errorf("label = %q", got)
	}
}

func TestRelative(t *testing.T) {
	for _, tt := range []struct {
		ns, self float64
		want     string
	}{
		{800, 8, "100× más lento"},
		{12, 8, "1.5× más lento"},
		{4, 8, "2.0× más rápido"},
		{0, 8, "?"},
	} {
		if got := relative(tt.ns, tt.self, false); got != tt.want {
			t.Errorf("relative(%v, %v) = %q, want %q", tt.ns, tt.self, got, tt.want)
		}
	}
}
