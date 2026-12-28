package main

import (
	"encoding/json"
	"testing"

	"github.com/AleHeinesen/music-track-match/reference/go/internal/replay"
)

func TestGroupedEvaluation(t *testing.T) {
	var suite replay.Suite
	if err := json.Unmarshal([]byte(`{"cases":[
        {"name":"missing","groups":["sparse","sparse"],"target":{"title":"Rain"},"candidates":[],"correctIds":["outside"]},
        {"name":"absent","groups":["sparse","edition"],"target":{"title":"Snow"},"candidates":[],"correctIds":[]},
        {"name":"wrong","groups":["edition"],"target":{"title":"Rain","artists":["Nova"],"durationMs":180000},
         "candidates":[{"id":"x","title":"Rain","artists":["Nova"],"durationMs":180000},{"id":"y","title":"Snow"}],"correctIds":["y"]}
    ]}`), &suite); err != nil {
		t.Fatal(err)
	}
	report, err := evaluate(suite, 2)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	type stats struct {
		Cases, Matchable, Absent, FixedWrongTop1, FixedAbstained int
		FixedTop1WhenPresent                                     *float64
		Playback                                                 decisions
	}
	var r struct {
		stats
		Groups map[string]stats
	}
	if err := json.Unmarshal(data, &r); err != nil {
		t.Fatal(err)
	}
	if r.Cases != 3 || r.Matchable != 2 || r.Absent != 1 || r.FixedWrongTop1 != 1 || r.FixedAbstained != 2 || r.Playback.Wrong != 1 {
		t.Errorf("repeats changed counts or missed wrong version: %s", data)
	}
	if s := r.Groups["sparse"]; s.Cases != 2 || s.FixedTop1WhenPresent != nil || s.Playback.Rejected != 2 {
		t.Errorf("sparse totals: %+v", s)
	}
	if s := r.Groups["edition"]; s.Cases != 2 || s.FixedTop1WhenPresent == nil || *s.FixedTop1WhenPresent != 0 || s.FixedWrongTop1 != 1 {
		t.Errorf("edition totals: %+v", s)
	}
}
