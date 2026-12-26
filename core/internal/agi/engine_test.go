package agi

import "testing"

func TestWeightedOrder(t *testing.T) {
	in := []carrierChoice{{id: 1, weight: 9}, {id: 2, weight: 1}}
	first := map[int64]int{}
	for i := 0; i < 5000; i++ {
		out := weightedOrder(in)
		if len(out) != 2 || out[0].id == out[1].id {
			t.Fatal("lost or repeated a carrier")
		}
		first[out[0].id]++
	}
	if first[1] < 4200 || first[1] > 4800 { // about 90%
		t.Fatalf("weight 9 carrier first %d of 5000 times", first[1])
	}
}

func TestSipCodeOf(t *testing.T) {
	if sipCodeOf("SIP 503 Service Unavailable") != "503" || sipCodeOf("") != "" {
		t.Fatal("sipCodeOf")
	}
}
