package studentremoval

import (
	"reflect"
	"testing"
)

func TestParsePeriods(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want []int
	}{{"3-4", []int{3, 4}}, {"9", []int{9}}, {"3至5", []int{3, 4, 5}}, {"", nil}, {"4-3", nil}, {"第3节", nil}, {"1-99", nil}} {
		got, err := ParsePeriods(tc.raw)
		if tc.want == nil {
			if err == nil {
				t.Errorf("%q accepted", tc.raw)
			}
			continue
		}
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%q = %v, %v", tc.raw, got, err)
		}
	}
}
