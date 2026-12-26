package domain

import (
	"strings"
	"testing"
)

func TestEndpointMatches(t *testing.T) {
	tests := []struct {
		subscribed []string
		event      string
		want       bool
	}{
		{[]string{"order.completed"}, "order.completed", true},
		{[]string{"order.completed"}, "order.refunded", false},
		{[]string{"order.completed"}, "order", false},
		{[]string{"a", "order.completed"}, "order.completed", true},
		{[]string{"*"}, "anything.at.all", true},
	}
	for _, tt := range tests {
		got := Endpoint{EventTypes: tt.subscribed}.Matches(tt.event)
		if got != tt.want {
			t.Errorf("Matches(%v, %q) = %v, want %v", tt.subscribed, tt.event, got, tt.want)
		}
	}
}

func TestValidateEventTypes(t *testing.T) {
	valid := [][]string{{"*"}, {"order.completed"}, {"a", "b-c", "d_e", "9lives"}}
	for _, v := range valid {
		if errs := ValidateEventTypes(v); len(errs) != 0 {
			t.Errorf("%v should be valid, got %v", v, errs)
		}
	}

	tooMany := make([]string, MaxEventTypes+1)
	for i := range tooMany {
		tooMany[i] = "e"
	}
	invalid := [][]string{
		nil,
		{},
		{"Order.Completed"},
		{"has space"},
		{".leading-dot"},
		{""},
		{strings.Repeat("a", 129)},
		tooMany,
	}
	for _, v := range invalid {
		if errs := ValidateEventTypes(v); len(errs) == 0 {
			t.Errorf("%q should be invalid", v)
		}
	}
}
