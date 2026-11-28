package compat

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// BenchmarkDefault parses and checks the rule table built into the binary,
// as every install and launch does.
func BenchmarkDefault(b *testing.B) {
	for b.Loop() {
		if _, err := Default(); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkPlan matches the recorded phones against the table and merges
// the matching rules into a plan.
func BenchmarkPlan(b *testing.B) {
	tab, err := Default()
	if err != nil {
		b.Fatal(err)
	}
	files, _ := filepath.Glob("testdata/*.json")
	var facts []Facts
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			b.Fatal(err)
		}
		var fx struct {
			Distro, Family, DE string
			Probe              Probe
		}
		if err := json.Unmarshal(data, &fx); err != nil {
			b.Fatal(err)
		}
		facts = append(facts, Facts{Probe: &fx.Probe, Distro: fx.Distro, Family: fx.Family, DE: fx.DE})
	}
	if len(facts) == 0 {
		b.Fatal("no fixtures")
	}
	for b.Loop() {
		for _, f := range facts {
			_ = PlanFor(tab.Match(f)).EnvList()
		}
	}
}
