package app

import (
	"os"
	"strings"
	"testing"
)

// REQ-TECH-QA-012: the public demo shows every feature of the catalog.
func TestDemoManifest_namesEveryFeature(t *testing.T) {
	data, err := os.ReadFile("../../../deploy/k8s/components/demo/kustomization.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range Catalog() {
		names = append(names, f.Name)
	}
	if want := "- SCHULKERN_FEATURES=" + strings.Join(names, ",") + "\n"; !strings.Contains(string(data), want) {
		t.Errorf("the component of the demo does not hold %q", want)
	}
}
