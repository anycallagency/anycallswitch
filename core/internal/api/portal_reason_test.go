package api

import "testing"

func TestCustomerReason(t *testing.T) {
	cases := []struct{ disp, in, want string }{
		{"NO ROUTE", "Every carrier in the route group was skipped.", "No route is available for this number right now. Try again later or contact support."},
		{"NO ROUTE", "The rate plan has no route group.", "No route is available for this number right now. Try again later or contact support."},
		{"NO ROUTE", "No price for this number in the customer's rate plan.", "No price for this number in the customer's rate plan."},
		{"NO CREDIT", "Not enough money.", "Not enough money."},
		{"FAILED", "No carrier completed the call.", ""},
		{"ANSWERED", "anything", ""},
	}
	for _, c := range cases {
		if got := customerReason(c.disp, c.in); got != c.want {
			t.Errorf("%s %q: got %q", c.disp, c.in, got)
		}
	}
}
