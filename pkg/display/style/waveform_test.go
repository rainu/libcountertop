package style

import (
	"slices"
	"testing"
)

func TestPeaksKeepTheLoudestBin(t *testing.T) {
	bins := []float32{0.1, 0.9, 0.2, 0.3, 0, 0.4}
	if got, want := peaks(bins, 3), []float32{0.9, 0.3, 0.4}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestPeaksReadTheMiddleOfAWideSpan(t *testing.T) {
	bins := []float32{1, 1, 1, 0.2, 0.5, 0.3, 0.1, 1, 1, 1}
	if got, want := peaks(bins, 1), []float32{0.5}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestPeaksFillMoreBarsThanBins(t *testing.T) {
	got := peaks([]float32{0.2, 0.8}, 4)
	if want := []float32{0.2, 0.2, 0.8, 0.8}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestPeaksOfNothing(t *testing.T) {
	if got := peaks(nil, 4); got != nil {
		t.Errorf("no bins gave %v", got)
	}
	if got := peaks([]float32{1}, 0); got != nil {
		t.Errorf("no room gave %v", got)
	}
}
