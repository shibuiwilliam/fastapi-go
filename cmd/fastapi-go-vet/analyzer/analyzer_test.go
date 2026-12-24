package analyzer_test

import (
	"testing"

	"golang.org/x/tools/go/analysis/analysistest"

	"github.com/shibuiwilliam/fastapi-go/cmd/fastapi-go-vet/analyzer"
)

func TestAnalyzer(t *testing.T) {
	for _, pkg := range []string{"tags", "paths", "clean", "noimport", "pbtags", "pbgrpc"} {
		t.Run(pkg, func(t *testing.T) {
			analysistest.Run(t, analysistest.TestData(), analyzer.Analyzer, pkg)
		})
	}
}
