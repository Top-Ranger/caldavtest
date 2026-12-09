package vcard

import (
	"strings"
	"testing"
)

func TestCardBuilder(t *testing.T) {
	data := Card("4.0", "Alice Example", "alice@example.com", "u-1@caldavtest.local")
	if err := Validate(data); err != nil {
		t.Fatalf("built card invalid: %v", err)
	}
	for _, want := range []string{"VERSION:4.0", "FN:Alice Example", "EMAIL;TYPE=work:alice@example.com"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("card missing %q", want)
		}
	}
}
