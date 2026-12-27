package api

import (
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"anycall-switch/internal/ivr"
)

func testStock() *ivrStock {
	return &ivrStock{
		sip:   map[int64]ivrSIP{7: {7, "alice", "Alice", "active"}, 8: {8, "bob", "", "disabled"}},
		clips: map[int64]ivrClip{3: {3, "Welcome", 4}},
		texts: map[string]int64{ivr.TextKey("Hello"): 5},
		ivrs:  map[int64]*ivrInfo{},
	}
}

func problemTexts(p []ivr.Problem) string {
	var out []string
	for _, x := range p {
		out = append(out, x.Text)
	}
	return strings.Join(out, "\n")
}

func TestIVRTemplates(t *testing.T) {
	st := testStock()
	for _, s := range []string{textGreeting, textLeave, textClosed} {
		st.texts[ivr.TextKey(s)] = 9
	}
	for _, name := range []string{"", "menu", "hours"} {
		f, err := ivrTemplate(name, 7, "")
		if err != nil || f.Clean() != nil {
			t.Fatalf("%q: %v", name, err)
		}
		if p := st.problems(0, f); len(p) > 0 {
			t.Errorf("%q starts with problems: %v", name, p)
		}
		if f, _ = ivrTemplate(name, 0, ""); len(st.problems(0, f)) == 0 {
			t.Errorf("%q without a SIP account has no problem", name)
		}
	}
	if f, err := ivrTemplate("empty", 7, ""); err != nil || len(f.Steps) != 0 {
		t.Errorf("empty: %v %v", f, err)
	}
	if _, err := ivrTemplate("other", 7, ""); err == nil {
		t.Error("an unknown template was accepted")
	}
	for tz, want := range map[string]string{"America/New_York": "America/New_York", "": "UTC", "Mars/Base": "UTC", "Local": "UTC"} {
		if f, err := ivrTemplate("hours", 7, tz); err != nil || f.Clean() != nil || f.Steps[0].TZ != want {
			t.Errorf("zone %q: %v %v", tz, f, err)
		}
	}
}

func TestIVRProblemsOfWhatItUses(t *testing.T) {
	st := testStock()
	f := &ivr.Flow{Entry: "a", Steps: []ivr.Step{
		{ID: "a", Type: ivr.Digits, Prompt: ivr.Prompt{Text: "Hello"}, Links: map[string]string{"1": "b", "2": "c", "3": "d"}},
		{ID: "b", Type: ivr.RingGroup, Members: []int64{7, 99}},
		{ID: "c", Type: ivr.Announce, Prompt: ivr.Prompt{AudioID: 98}},
		{ID: "d", Type: ivr.Menu, MenuID: 2},
	}}
	got := problemTexts(st.problems(1, f))
	for _, want := range []string{"a SIP account it rings", "its recording does not exist", "the IVR it goes to does not exist"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if err := st.foreign(f, &ivr.Flow{}); err == nil {
		t.Error("ids of somebody else were accepted")
	}
	if err := st.foreign(f, f); err != nil {
		t.Errorf("a flow that lost a SIP account cannot be saved: %v", err)
	}
	f.Steps[1].Members, f.Steps[2].Prompt = []int64{7}, ivr.Prompt{Text: "New text"}
	st.ivrs[2] = &ivrInfo{id: 2, name: "Night", flow: &ivr.Flow{}}
	got = problemTexts(st.problems(1, f))
	if !strings.Contains(got, "no voice yet") || !strings.Contains(got, `"Night" it goes to is switched off`) {
		t.Errorf("got:\n%s", got)
	}
	st.ivrs[2].enabled, f.Steps[2].Prompt = true, ivr.Prompt{AudioID: 3}
	if p := st.problems(1, f); len(p) > 0 {
		t.Errorf("complete flow: %v", p)
	}
}

// Two IVRs that lead to each other can both be switched on, and a number on one counts for the other.
func TestIVRCircle(t *testing.T) {
	st := testStock()
	to := func(id int64) *ivr.Flow {
		return &ivr.Flow{Entry: "a", Steps: []ivr.Step{{ID: "a", Type: ivr.Digits, Prompt: ivr.Prompt{Text: "Hello"}, Links: map[string]string{"1": "b"}},
			{ID: "b", Type: ivr.Menu, MenuID: id}}}
	}
	st.ivrs[1] = &ivrInfo{id: 1, name: "Day", flow: to(2), numbers: []string{"12025550101"}}
	st.ivrs[2] = &ivrInfo{id: 2, name: "Night", flow: to(1)}
	st.ivrs[3] = &ivrInfo{id: 3, name: "Alone", flow: to(3)}
	if p := st.problems(1, st.ivrs[1].flow); len(p) > 0 {
		t.Errorf("the first of a pair cannot be switched on: %v", p)
	}
	if got := st.liveNumbers(2); !slices.Equal(got, []string{"12025550101"}) {
		t.Errorf("numbers that lead to 2: %v", got)
	}
	if got := st.liveNumbers(3); len(got) != 0 {
		t.Errorf("numbers that lead to 3: %v", got)
	}
}

func TestIVRSimulate(t *testing.T) {
	st := testStock()
	f, _ := ivrTemplate("menu", 7, "")
	if err := f.Clean(); err != nil {
		t.Fatal(err)
	}
	run := func(keys []string, out map[string]string) (string, any, any) {
		m := simulate(f, st, 1, keys, time.Now(), out)
		var kinds []string
		for _, e := range m["events"].([]simEvent) {
			if e.Step == "" {
				t.Errorf("event without a step: %+v", e)
			}
			kinds = append(kinds, e.Step+":"+e.Kind)
		}
		return strings.Join(kinds, " "), m["waiting"], m["ended"]
	}
	if ev, w, end := run(nil, nil); ev != "s1:play" || w == nil || w.(*simWait).Step != "s1" || end != "" {
		t.Errorf("no key given: %s %v %v", ev, w, end)
	}
	if ev, w, end := run([]string{"1"}, map[string]string{"1:s2": "talked"}); ev != "s1:play s1:note s2:ring s2:talked" || w != nil || end != "Connected by SIP account." {
		t.Errorf("talked: %s %v %v", ev, w, end)
	}
	if ev, _, end := run([]string{"1"}, nil); ev != "s1:play s1:note s2:ring s2:noanswer s3:play s3:voicemail" || end != "Ended in voicemail." {
		t.Errorf("no answer: %s %v", ev, end)
	}
	if ev, _, end := run([]string{"", "", ""}, nil); !strings.HasSuffix(ev, "s3:play s3:voicemail") || end != "Ended in voicemail." {
		t.Errorf("silent caller: %s %v", ev, end)
	}
	// into another IVR and what it says there
	st.ivrs[2] = &ivrInfo{id: 2, name: "Night", enabled: true, flow: &ivr.Flow{Entry: "s1", Steps: []ivr.Step{{ID: "s1", Type: ivr.Hangup, Prompt: ivr.Prompt{AudioID: 3}}}}}
	f = &ivr.Flow{Entry: "m", Steps: []ivr.Step{{ID: "m", Type: ivr.Menu, MenuID: 2}}}
	ev := simulate(f, st, 1, nil, time.Now(), nil)["events"].([]simEvent)
	if len(ev) != 2 || ev[0].Step != "m" || ev[0].IVR != 0 || ev[1].IVR != 2 || !strings.Contains(ev[1].Text, "Welcome") {
		t.Errorf("other IVR: %+v", ev)
	}
}

// Two IVRs made from a template have the same step ids, and one step can ring several times.
func TestIVRSimulateOutcomes(t *testing.T) {
	st := testStock()
	menu := func(next ivr.Step) *ivr.Flow {
		return &ivr.Flow{Entry: "s1", Steps: []ivr.Step{{ID: "s1", Type: ivr.Digits, Tries: 1, Links: map[string]string{"1": "s2"}},
			{ID: "s2", Type: ivr.SIP, Members: []int64{7}, Links: map[string]string{ivr.LinkNext: "s3"}}, next}}
	}
	st.ivrs[2] = &ivrInfo{id: 2, name: "Night", enabled: true, flow: menu(ivr.Step{ID: "s3", Type: ivr.Hangup})}
	last := func(m map[string]any) string {
		ev := m["events"].([]simEvent)
		return ev[len(ev)-1].Kind
	}
	other := menu(ivr.Step{ID: "s3", Type: ivr.Menu, MenuID: 2})
	for id := range int64(2) { // saved, and new without an id
		out := map[string]string{fmt.Sprintf("%d:s2", id): "noanswer", "2:s2": "talked"}
		if m := simulate(other, st, id, []string{"1", "1"}, time.Now(), out); m["ended"] != "Connected by SIP account." {
			t.Errorf("IVR %d: the other IVR's ring took the outcome of this one: %v", id, m)
		}
		if m := simulate(other, st, id, []string{"1", "1"}, time.Now(), map[string]string{fmt.Sprintf("%d:s2", id): "talked"}); last(m) != "talked" {
			t.Errorf("IVR %d: %v", id, m)
		}
	}
	again := &ivr.Flow{Entry: "s1", Steps: []ivr.Step{{ID: "s1", Type: ivr.Digits, Tries: 1, Links: map[string]string{"1": "s2"}},
		{ID: "s2", Type: ivr.SIP, Members: []int64{7}, Links: map[string]string{ivr.LinkNext: "s1"}}}}
	if m := simulate(again, st, 1, []string{"1", "1"}, time.Now(), map[string]string{"1:s2": "noanswer,talked"}); last(m) != "talked" {
		t.Errorf("answered at the second ring: %v", m)
	}
	if m := simulate(again, st, 1, []string{"1", "1"}, time.Now(), map[string]string{"1:s2": "noanswer"}); m["waiting"] == nil {
		t.Errorf("not answered twice: %v", m)
	}
}

func TestSimTime(t *testing.T) {
	f := &ivr.Flow{Steps: []ivr.Step{{ID: "a", Type: ivr.Hours, TZ: "America/New_York"}}}
	if got, good := simTime("2026-12-28T10:30", f); !good || got.UTC().Hour() != 15 {
		t.Errorf("wall clock: %v %v", got, good)
	}
	if got, good := simTime("2026-12-28T10:30:00Z", f); !good || got.UTC().Hour() != 10 {
		t.Errorf("with zone: %v %v", got, good)
	}
	if _, good := simTime("tomorrow", f); good {
		t.Error("nonsense was accepted")
	}
}

func TestNoVoice(t *testing.T) {
	staff, customer := dscope{}, dscope{cust: 4}
	if why := noVoice(map[string]string{"elevenlabs_api_key": "k", "ai_default_voice": "v"}, customer); why != "" {
		t.Errorf("ready, but: %s", why)
	}
	for _, set := range []map[string]string{{}, {"elevenlabs_api_key": "k"}, {"elevenlabs_api_key": "k", "ai_default_voice": "provider:voice"}} {
		if why := noVoice(set, staff); !strings.Contains(why, "AI Setup") {
			t.Errorf("staff are not told where: %q", why)
		}
		if why := noVoice(set, customer); why == "" || strings.Contains(why, "ElevenLabs") {
			t.Errorf("customer reads %q", why)
		}
	}
}

func TestStoredFlow(t *testing.T) {
	f := &ivr.Flow{Steps: []ivr.Step{{ID: "a", Type: ivr.Announce, Prompt: ivr.Prompt{Text: strings.Repeat("<", 1000)}}}}
	raw, err := storedFlow(f)
	if err != nil || len(raw) > 1200 {
		t.Errorf("%d bytes for 1000 characters, %v", len(raw), err)
	}
	if g, err := ivr.Parse([]byte(raw)); err != nil || g.Steps[0].Prompt.Text != f.Steps[0].Prompt.Text {
		t.Errorf("read back: %v", err)
	}
	for range 70 {
		f.Steps = append(f.Steps, f.Steps[0])
	}
	if _, err := storedFlow(f); err == nil {
		t.Error("a flow over the limit was accepted")
	}
}

func TestSplitTries(t *testing.T) {
	line := func(seq int, carrier, status string) map[string]any {
		return map[string]any{"seq": seq, "carrier": carrier, "status": status, "started_at": nil, "note": status}
	}
	tries, path := splitTries([]map[string]any{line(1, "", "IVR"), line(2, "", "NOANSWER"), line(3, "Acme", "ANSWER")}, false)
	if len(tries) != 1 || tries[0]["carrier"] != "Acme" || len(path) != 2 || path[1]["note"] != "NOANSWER" {
		t.Errorf("IVR call: %v %v", tries, path)
	}
	tries, path = splitTries([]map[string]any{line(1, "", "NOANSWER"), line(2, "Acme", "ANSWER")}, true)
	if len(tries) != 2 || tries[0]["carrier"] != "" || tries[1]["carrier"] != "Carrier 2" || len(path) != 0 {
		t.Errorf("without an IVR, names hidden: %v %v", tries, path)
	}
}

func TestServeWAV(t *testing.T) {
	r := httptest.NewRequest("GET", "/x?download=1", nil)
	r.Header.Set("Range", "bytes=0-3")
	w := httptest.NewRecorder()
	serveWAV(w, r, "voicemail-9", []byte("RIFF....WAVE"))
	h := w.Header()
	if w.Code != 206 || w.Body.String() != "RIFF" || h.Get("Content-Type") != "audio/wav" || h.Get("X-Content-Type-Options") != "nosniff" ||
		h.Get("Cache-Control") != "private, no-store" || h.Get("Content-Disposition") != `attachment; filename="voicemail-9.wav"` {
		t.Errorf("%d %q %v", w.Code, w.Body, h)
	}
}
