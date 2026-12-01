package task

import (
	"math"
	"testing"
)

func TestInterpolateTetrahedronBranchWeights(t *testing.T) {
	v000 := RGB{R: 1}
	v100 := RGB{R: 2}
	v010 := RGB{R: 3}
	v001 := RGB{R: 4}
	v110 := RGB{R: 5}
	v101 := RGB{R: 6}
	v011 := RGB{R: 7}
	v111 := RGB{R: 8}

	cases := []struct {
		name     string
		r, g, b  float64
		expected float64
	}{
		{"r>=g>=b", 0.8, 0.5, 0.2, 3.9},
		{"r>=b>g", 0.8, 0.2, 0.5, 4.2},
		{"b>r>=g", 0.2, 0.1, 0.8, 4.0},
		{"b>=g>r", 0.1, 0.2, 0.8, 4.1},
		{"g>b>=r", 0.1, 0.8, 0.5, 4.7},
		{"g>r>b", 0.5, 0.8, 0.1, 3.9},
	}
	for _, tc := range cases {
		got := interpolateTetrahedron(
			v000, v100, v010, v001, v110, v101, v011, v111,
			tc.r, tc.g, tc.b,
		)
		if math.Abs(got.R-tc.expected) > 1e-12 {
			t.Fatalf("%s: want R=%v, got %v", tc.name, tc.expected, got.R)
		}
	}
}
