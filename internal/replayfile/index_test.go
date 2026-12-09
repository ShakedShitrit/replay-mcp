package replayfile

import "testing"

func headerFixture() *Header {
	return &Header{Properties: map[string]any{
		"Id": "ABC", "MapName": "stadium_p", "TeamSize": 2, "Team0Score": 1, "Team1Score": 0,
		"NumFrames": 300, "RecordFPS": 30.0, "PlayerName": "Shak",
		"Goals": []map[string]any{{"frame": 150, "PlayerName": "Shak", "PlayerTeam": 0}},
		"PlayerStats": []map[string]any{
			{"Name": "Shak", "Team": 0, "Goals": 1, "Platform": "OnlinePlatform_Steam"},
			{"Name": "Mate", "Team": 0},
			{"Name": "Opp", "Team": 1, "bBot": true},
		},
	}}
}

func TestFromHeaderOffline(t *testing.T) {
	idx := FromHeader(headerFixture())
	if idx.Duration != 10 || idx.Score != [2]int{1, 0} || idx.RecordedBy != "Shak" || len(idx.Players) != 3 || !idx.Players[2].Bot {
		t.Fatalf("header fields wrong: %+v", idx)
	}
	if len(idx.Goals) != 1 || idx.Goals[0].Time != 5 || idx.Goals[0].Clock != "" || idx.Scanned {
		t.Fatalf("offline goal = %+v, want estimated time 5s and no clock", idx.Goals)
	}
}

func TestApplyScan(t *testing.T) {
	idx := FromHeader(headerFixture())
	times := make([]float64, 300)
	for i := range times {
		times[i] = float64(i) / 30
	}
	scan := &Scan{
		FrameTimes: times,
		ClockSegments: []ClockSegment{
			{SecondsRemaining: 133, StartFrame: 0, EndFrame: 89},
			{SecondsRemaining: 132, StartFrame: 90, EndFrame: 299},
		},
		// Deliberately unordered: ApplyScan sorts.
		Touches: []Touch{
			{Frame: 120, Time: 4, Player: "Shak", Team: 0, CarZ: 650, BallZ: 700, BallSpeedKPH: 90},
			{Frame: 30, Time: 1, Player: "Mate", Team: 0, CarZ: 17},
			{Frame: 60, Time: 2, Player: "Shak", Team: 0, CarZ: 17},
		},
	}
	if err := idx.ApplyScan(scan); err != nil {
		t.Fatal(err)
	}
	g := idx.Goals[0]
	if g.Clock != "2:12" || g.Assister != "Mate" || g.Shot == nil || g.Shot.Frame != 120 || !g.Shot.Aerial {
		t.Fatalf("goal after scan = %+v (shot %+v)", g, g.Shot)
	}
	if idx.Touches[0].Player != "Mate" || idx.Touches[0].Clock != "2:13" || idx.Touches[0].Aerial {
		t.Errorf("first touch = %+v", idx.Touches[0])
	}
}

func TestShotIsNilForOwnGoalOrDeflection(t *testing.T) {
	idx := FromHeader(headerFixture())
	times := make([]float64, 300)
	for i := range times {
		times[i] = float64(i) / 30
	}
	_ = idx.ApplyScan(&Scan{FrameTimes: times, Touches: []Touch{
		{Frame: 100, Player: "Shak", Team: 0},
		{Frame: 140, Player: "Opp", Team: 1},
	}})
	if g := idx.Goals[0]; g.Shot != nil || g.Assister != "" {
		t.Errorf("deflected goal got shot %+v assister %q", g.Shot, g.Assister)
	}
}
