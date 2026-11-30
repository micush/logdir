package mcp

import "testing"

func TestHostSeriesAvgPeak(t *testing.T) {
	if seriesAvg([]float64{-1, -1}) != nil || seriesPeak([]float64{-1}, nil) != nil {
		t.Fatal("no data must give nil")
	}
	if a := seriesAvg([]float64{-1, 10, 20, -1, 30}); a == nil || *a != 20 {
		t.Fatalf("avg %v", a)
	}
	if p := seriesPeak([]float64{-1, 10, 95.555}, []float64{40, -1}); p == nil || *p != 95.56 {
		t.Fatalf("peak %v", p)
	}
	if p := seriesPeak([]float64{0}); p == nil || *p != 0 {
		t.Fatalf("an idle 0 is data: %v", p)
	}
}
