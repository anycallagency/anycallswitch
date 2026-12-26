package notify

import "testing"

func TestRender(t *testing.T) {
	got := Render("Hi {name}, balance {balance} {missing}", map[string]string{"name": "Ana", "balance": "$1.00"})
	if got != "Hi Ana, balance $1.00 {missing}" {
		t.Fatal(got)
	}
}
