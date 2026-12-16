package progress_test

import (
	"context"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/progress"
)

func TestAReportReachesWhoeverListensOnTheContext(t *testing.T) {
	var got []progress.Report
	ctx := progress.With(t.Context(), func(r progress.Report) { got = append(got, r) })
	progress.Tell(ctx, progress.Report{Phase: progress.Reading})
	progress.Tell(context.WithoutCancel(ctx), progress.Report{Phase: progress.Fetching, Item: "Song"})
	if len(got) != 2 || got[0].Phase != progress.Reading || got[1].Item != "Song" {
		t.Errorf("reports = %+v, want reading then fetching Song", got)
	}
}

func TestAReportNobodyListensForGoesNowhere(t *testing.T) {
	progress.Tell(t.Context(), progress.Report{Phase: progress.Reading})
}
