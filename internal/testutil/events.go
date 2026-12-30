// Package testutil provides shared test helpers for harness packages.
package testutil

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/rumpl/harness"
)

// AssertEvents fails the test if got and want differ in length or in any
// [harness.Event] field, including dereferenced [harness.Usage] values.
func AssertEvents(t *testing.T, got, want []harness.Event) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("len(events) = %d, want %d\ngot:  %s\nwant: %s",
			len(got), len(want), formatEvents(got), formatEvents(want))
	}
	for i := range got {
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Errorf("event[%d] =\n  got:  %s\n  want: %s",
				i, formatEvent(got[i]), formatEvent(want[i]))
		}
	}
}

func formatEvents(events []harness.Event) string {
	formatted := make([]string, len(events))
	for i, ev := range events {
		formatted[i] = formatEvent(ev)
	}
	return fmt.Sprintf("%v", formatted)
}

func formatEvent(ev harness.Event) string {
	if ev.Usage == nil {
		return fmt.Sprintf("%+v", ev)
	}
	return fmt.Sprintf("%+v (Usage: %+v)", ev, *ev.Usage)
}
