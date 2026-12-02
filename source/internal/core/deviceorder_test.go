package core

import (
	"reflect"
	"strings"
	"testing"
)

func TestCleanDeviceOrder(t *testing.T) {
	got, err := cleanDeviceOrder([]string{"10.0.0.2", "10.0.0.1", "10.0.0.2", "fd00::5"})
	if want := []string{"10.0.0.2", "10.0.0.1", "fd00::5"}; err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, %v; want %v", got, err, want) // the order is kept (not sorted), repeats dropped
	}
	if got, err := cleanDeviceOrder(nil); got != nil || err != nil {
		t.Fatalf("empty: %v %v", got, err)
	}
	for _, bad := range [][]string{{""}, {"a\nb"}, {strings.Repeat("x", 129)}} {
		if _, err := cleanDeviceOrder(bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}
