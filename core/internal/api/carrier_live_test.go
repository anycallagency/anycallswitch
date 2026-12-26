package api

import "testing"

func TestParseTrunkLive(t *testing.T) {
	regs := `
 <Registration/ServerURI..............................>  <Auth....................>  <Status.......>
==========================================================================================
 carrier-3/sip:sip.example.net:5060                       carrier-3                   Registered        (exp. 3542s)
 carrier-4/sip:203.0.113.9:5060                           carrier-4                   Rejected
 numprov-2/sip:198.51.100.1:5060                          numprov-2                   Registered
`
	cons := `
  Contact:  carrier-1/sip:sip.example.org:5060         ed25bd63e9 NonQual        -nan
  Contact:  carrier-3/sip:sip.example.net:5060         aa11bb22cc Avail         12.345
  Contact:  carrier-5/sip:192.0.2.7:5060               cc33dd44ee Unavail        0.000
  Contact:  carrier-5/sip:192.0.2.8:5060               ff55aa66bb Avail          8.100
  Contact:  alice/sip:alice@10.0.0.1:5060              1234567890 Avail          3.000
`
	got := parseTrunkLive(regs, cons)
	if len(got) != 4 {
		t.Fatalf("want 4 trunks (carriers only), got %d: %+v", len(got), got)
	}
	if g := got["3"]; g.Registration != "Registered" || g.RegDetail != "exp. 3542s" || g.FarEnd != "Avail" || g.RTTms != 12.345 {
		t.Errorf("carrier 3: %+v", g)
	}
	if g := got["4"]; g.Registration != "Rejected" || g.FarEnd != "" {
		t.Errorf("carrier 4: %+v", g)
	}
	if g := got["1"]; g.FarEnd != "NonQual" || g.RTTms != 0 || g.Registration != "" {
		t.Errorf("carrier 1: %+v", g)
	}
	if g := got["5"]; g.FarEnd != "Avail" || g.RTTms != 8.1 {
		t.Errorf("carrier 5 should show its reachable contact: %+v", g)
	}
}
