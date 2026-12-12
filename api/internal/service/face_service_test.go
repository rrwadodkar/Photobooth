package service

import (
	"math"
	"testing"

	"github.com/google/uuid"
)

func TestL2Distance(t *testing.T) {
	if got := l2([]float64{1, 0, 0}, []float64{1, 0, 0}); got != 0 {
		t.Errorf("identical vectors l2 = %v, want 0", got)
	}
	if got := l2([]float64{0, 3}, []float64{4, 0}); math.Abs(got-5) > 1e-9 {
		t.Errorf("3-4-5 vector l2 = %v, want 5", got)
	}
}

func TestIOU(t *testing.T) {
	a := [4]float64{0.1, 0.1, 0.4, 0.4}
	if got := iou(a, a); math.Abs(got-1.0) > 1e-9 {
		t.Errorf("identical box iou = %v, want 1", got)
	}
	disjoint := [4]float64{0.6, 0.6, 0.2, 0.2}
	if got := iou(a, disjoint); got != 0 {
		t.Errorf("disjoint box iou = %v, want 0", got)
	}
}

func TestBestMatch(t *testing.T) {
	alice := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	bob := uuid.MustParse("22222222-2222-2222-2222-222222222222")

	byPerson := map[uuid.UUID][][]float64{
		alice: {{1, 0, 0}},
		bob:   {{0, 1, 0}},
	}
	bestP, bestD, secondP, secondD := bestMatch([]float64{0.99, 0.01, 0}, byPerson)
	if bestP != alice {
		t.Fatalf("bestPerson = %s, want %s", bestP, alice)
	}
	if secondP != bob {
		t.Fatalf("secondPerson = %s, want %s", secondP, bob)
	}
	if bestD >= secondD {
		t.Errorf("expected bestDist (%v) < secondDist (%v)", bestD, secondD)
	}
}
