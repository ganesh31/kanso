package ingest

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"kanso/internal/data"
	"kanso/internal/market"
)

// weekdays returns n weekday bars from start (a weekday) at close c.
func weekdays(start market.Date, n int, c float64) []market.Bar {
	out := make([]market.Bar, 0, n)
	for d := start.Time(); len(out) < n; d = d.AddDate(0, 0, 1) {
		if wd := d.Weekday(); wd == time.Saturday || wd == time.Sunday {
			continue
		}
		out = append(out, market.Bar{Date: market.Date(d.Format(market.DateLayout)), Open: c, High: c, Low: c, Close: c, Volume: 1000})
	}
	return out
}

func storedBars(t *testing.T, st *data.Store, symbol string) []market.Bar {
	t.Helper()
	in, err := st.Instrument(context.Background(), symbol)
	if err != nil {
		t.Fatal(err)
	}
	bars, err := st.Daily(context.Background(), in.ID, "", "9999-12-31")
	if err != nil {
		t.Fatal(err)
	}
	return bars
}

func lastLog(t *testing.T, st *data.Store, symbol string) data.IngestEntry {
	t.Helper()
	log, err := st.IngestLog(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for i := len(log) - 1; i >= 0; i-- {
		if log[i].Symbol == symbol {
			return log[i]
		}
	}
	t.Fatalf("no ingest log for %s", symbol)
	return data.IngestEntry{}
}

func optsTo(to market.Date, symbols ...string) Options {
	o := opts(symbols...)
	o.To = to
	return o
}

// backfilled stores TCS and ^NSEI from src up to to and returns the store.
func backfilled(t *testing.T, src *fakeSource, to market.Date) *data.Store {
	t.Helper()
	st := openStore(t)
	if _, err := Backfill(context.Background(), st, src, optsTo(to, "TCS")); err != nil {
		t.Fatal(err)
	}
	src.asked = nil
	return st
}

func TestIngestSummaryReportsBehindInstruments(t *testing.T) {
	src := &fakeSource{bars: map[string][]market.Bar{
		"^NSEI":   weekdays("2026-11-02", 13, 24000), // through 2026-11-18
		"INFY.NS": weekdays("2026-11-02", 13, 1500),
		"TCS.NS":  weekdays("2026-11-02", 12, 4000), // Yahoo lags: through 2026-11-17
	}}
	sum, err := Update(context.Background(), openStore(t), src, optsTo("2026-11-18", "TCS", "INFY"))
	if err != nil {
		t.Fatal(err)
	}
	if sum.AsOf != "2026-11-18" || !cmp.Equal([]string{"TCS"}, sum.Behind) {
		t.Fatalf("as of %q, behind %v", sum.AsOf, sum.Behind)
	}
	if got, want := sum.Freshness(), "data as of 2026-11-18; 1 instrument behind: TCS"; got != want {
		t.Fatalf("Freshness() = %q, want %q", got, want)
	}
}

// freshStore holds ^NSEI and TCS through 2026-11-18 (a Wednesday) and INFY
// through infyTo.
func freshStore(t *testing.T, infyTo int) *data.Store {
	t.Helper()
	src := &fakeSource{bars: map[string][]market.Bar{
		"^NSEI":   weekdays("2026-11-02", 13, 24000),
		"TCS.NS":  weekdays("2026-11-02", 13, 4000),
		"INFY.NS": weekdays("2026-11-02", infyTo, 1500),
	}}
	st := openStore(t)
	if _, err := Backfill(context.Background(), st, src, optsTo("2026-11-18", "TCS", "INFY")); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestOnlyIfBehindSkipsWhenFresh(t *testing.T) {
	st := freshStore(t, 13)
	need, reason, err := NeedsUpdate(context.Background(), st, "NIFTY50", "2026-11-19")
	if err != nil || need {
		t.Fatalf("NeedsUpdate = %v (%s), %v; want skip", need, reason, err)
	}
}

func TestOnlyIfBehindRunsWhenAnInstrumentIsBehind(t *testing.T) {
	st := freshStore(t, 12)
	need, reason, err := NeedsUpdate(context.Background(), st, "NIFTY50", "2026-11-19")
	if err != nil || !need || !strings.Contains(reason, "INFY") {
		t.Fatalf("NeedsUpdate = %v (%s), %v; want run naming INFY", need, reason, err)
	}
}

func TestOnlyIfBehindRunsWhenBenchmarkMissesPreviousWeekday(t *testing.T) {
	st := freshStore(t, 13)
	// Friday 2026-11-20 morning: the benchmark should have Thursday's bar.
	need, reason, err := NeedsUpdate(context.Background(), st, "NIFTY50", "2026-11-20")
	if err != nil || !need || !strings.Contains(reason, "2026-11-19") {
		t.Fatalf("NeedsUpdate = %v (%s), %v; want run", need, reason, err)
	}
	// Monday 2026-11-23 morning: the previous weekday is Friday 2026-11-20.
	if need, reason, _ := NeedsUpdate(context.Background(), st, "NIFTY50", "2026-11-23"); !need || !strings.Contains(reason, "2026-11-20") {
		t.Fatalf("Monday: NeedsUpdate = %v (%s); want run for Friday", need, reason)
	}
}

func TestOnlyIfBehindRunsOnAnEmptyStore(t *testing.T) {
	if need, _, err := NeedsUpdate(context.Background(), openStore(t), "NIFTY50", "2026-11-19"); err != nil || !need {
		t.Fatalf("NeedsUpdate = %v, %v; want run", need, err)
	}
}

func TestBackfillRerunWithLaterFromKeepsOneBasis(t *testing.T) {
	src := &fakeSource{bars: map[string][]market.Bar{"TCS.NS": weekdays("2016-01-01", 2000, 200), "^NSEI": weekdays("2016-01-01", 2000, 21000)}}
	st := backfilled(t, src, "2023-08-31")

	// A split since: Yahoo now serves all history at half. Rerunning the
	// backfill from 2020 must neither drop the 2016-2019 bars nor keep
	// them at the old scale.
	src.bars["TCS.NS"] = weekdays("2016-01-01", 2000, 100)
	o := optsTo("2023-08-31", "TCS")
	o.From = "2020-01-01"
	if _, err := Backfill(context.Background(), st, src, o); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(weekdays("2016-01-01", 2000, 100), storedBars(t, st, "TCS")); diff != "" {
		t.Fatalf("TCS history dropped or on mixed bases (-want +got):\n%s", diff)
	}
	if got := src.asked[1]; got != "TCS.NS 2016-01-01..2023-08-31" {
		t.Fatalf("asked %q, want the fetch widened to the earliest stored bar", got)
	}
}

func TestBackfillRerunWithEarlierToKeepsLaterBars(t *testing.T) {
	src := &fakeSource{bars: map[string][]market.Bar{"TCS.NS": weekdays("2023-01-02", 200, 200), "^NSEI": weekdays("2023-01-02", 200, 21000)}}
	st := backfilled(t, src, "2023-08-31")

	// Rerunning with an earlier -to must not drop the bars stored after it.
	o := optsTo("2023-06-30", "TCS")
	o.From = "2023-01-02"
	if _, err := Backfill(context.Background(), st, src, o); err != nil {
		t.Fatal(err)
	}
	if got := storedBars(t, st, "TCS"); got[len(got)-1].Date != "2023-08-31" {
		t.Fatalf("last stored bar %s, want 2023-08-31", got[len(got)-1].Date)
	}
	if got := src.asked[1]; got != "TCS.NS 2023-01-02..2023-08-31" {
		t.Fatalf("asked %q, want the fetch widened to the latest stored bar", got)
	}
}

func TestUpdateRefetchKeepsHistoryBeforeFrom(t *testing.T) {
	src := &fakeSource{
		bars:  map[string][]market.Bar{"TCS.NS": weekdays("2003-01-01", 300, 200), "^NSEI": weekdays("2003-01-01", 305, 21000)},
		split: map[string][]data.Split{},
	}
	st := openStore(t)
	o := optsTo("2004-02-24", "TCS")
	o.From = "2003-01-01"
	if _, err := Backfill(context.Background(), st, src, o); err != nil {
		t.Fatal(err)
	}
	// The update runs with the default -from (2005), after a split.
	src.bars["TCS.NS"] = weekdays("2003-01-01", 305, 100)
	src.split["TCS.NS"] = []data.Split{{Date: "2004-02-27", Numerator: 2, Denominator: 1}}
	if _, err := Update(context.Background(), st, src, optsTo("2004-03-02", "TCS")); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(weekdays("2003-01-01", 305, 100), storedBars(t, st, "TCS")); diff != "" {
		t.Fatalf("TCS history (-want +got):\n%s", diff)
	}
}

func TestUpdateUpsertsWhenOverlapMatches(t *testing.T) {
	old := weekdays("2024-01-01", 65, 100) // through 2024-03-29
	src := &fakeSource{bars: map[string][]market.Bar{"TCS.NS": old, "^NSEI": weekdays("2024-01-01", 65, 21000)}}
	st := backfilled(t, src, "2024-03-29")

	// Yahoo now has a week more, and the overlap differs by exactly 0.5%.
	fresh := weekdays("2024-01-01", 70, 100.5) // through 2024-04-05
	src.bars["TCS.NS"] = fresh
	src.bars["^NSEI"] = weekdays("2024-01-01", 70, 21000)
	if _, err := Update(context.Background(), st, src, optsTo("2024-04-05", "TCS")); err != nil {
		t.Fatal(err)
	}

	if diff := cmp.Diff([]string{"^NSEI 2024-03-19..2024-04-05", "TCS.NS 2024-03-19..2024-04-05"}, src.asked); diff != "" {
		t.Fatalf("asked (-want +got):\n%s", diff)
	}
	want := append(append([]market.Bar{}, old[:56]...), fresh[56:]...) // fresh[56] is 2024-03-19
	if diff := cmp.Diff(want, storedBars(t, st, "TCS")); diff != "" {
		t.Fatalf("TCS bars (-want +got):\n%s", diff)
	}
	if e := lastLog(t, st, "TCS"); e.Status != StatusOK || e.LatestBarDate != "2024-04-05" {
		t.Fatalf("TCS log = %+v", e)
	}
}

func TestUpdateTwiceIsIdempotent(t *testing.T) {
	src := &fakeSource{bars: map[string][]market.Bar{"TCS.NS": weekdays("2024-01-01", 70, 100), "^NSEI": weekdays("2024-01-01", 70, 21000)}}
	st := backfilled(t, src, "2024-03-29")
	for range 2 {
		if _, err := Update(context.Background(), st, src, optsTo("2024-04-05", "TCS")); err != nil {
			t.Fatal(err)
		}
		if diff := cmp.Diff(weekdays("2024-01-01", 70, 100), storedBars(t, st, "TCS")); diff != "" {
			t.Fatalf("TCS bars (-want +got):\n%s", diff)
		}
		if e := lastLog(t, st, "TCS"); strings.Contains(e.Message, "refetched") {
			t.Fatalf("unchanged data refetched: %+v", e)
		}
	}
}

func TestUpdateRefetchesWhenOverlapRestated(t *testing.T) {
	old := weekdays("2024-01-01", 65, 100) // through 2024-03-29
	src := &fakeSource{bars: map[string][]market.Bar{"TCS.NS": old, "^NSEI": weekdays("2024-01-01", 65, 21000)}}
	st := backfilled(t, src, "2024-03-29")

	// No split event, but Yahoo has restated history: one overlapping
	// close is 0.6% off, and older bars outside the window changed too.
	fresh := weekdays("2024-01-01", 70, 100)
	fresh[60].Close = 100.6 // 2024-03-25, inside the overlap
	for i := range 40 {
		fresh[i].Close = 50
	}
	src.bars["TCS.NS"] = fresh
	src.bars["^NSEI"] = weekdays("2024-01-01", 70, 21000)
	if _, err := Update(context.Background(), st, src, optsTo("2024-04-05", "TCS")); err != nil {
		t.Fatal(err)
	}

	if diff := cmp.Diff([]string{"^NSEI 2024-03-19..2024-04-05", "TCS.NS 2024-03-19..2024-04-05", "TCS.NS 2005-01-01..2024-04-05"}, src.asked); diff != "" {
		t.Fatalf("asked (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(fresh, storedBars(t, st, "TCS")); diff != "" {
		t.Fatalf("TCS bars not replaced (-want +got):\n%s", diff)
	}
	if e := lastLog(t, st, "TCS"); e.Status != StatusOK || !strings.Contains(e.Message, "refetched: restated") {
		t.Fatalf("TCS log = %+v", e)
	}
}

func TestUpdateRefetchesFullHistoryOnSplit(t *testing.T) {
	old := weekdays("2016-01-01", 2000, 200) // through 2023-08-31
	src := &fakeSource{
		bars:  map[string][]market.Bar{"TCS.NS": old, "^NSEI": weekdays("2016-01-01", 2005, 21000)},
		split: map[string][]data.Split{},
	}
	st := backfilled(t, src, "2023-08-31")

	// A 2-for-1 split on 2023-09-05: Yahoo rescales all history to half.
	src.bars["TCS.NS"] = weekdays("2016-01-01", 2005, 100)
	src.split["TCS.NS"] = []data.Split{{Date: "2023-09-05", Numerator: 2, Denominator: 1}}
	if _, err := Update(context.Background(), st, src, optsTo("2023-09-07", "TCS")); err != nil {
		t.Fatal(err)
	}

	if diff := cmp.Diff([]string{"^NSEI 2023-08-21..2023-09-07", "TCS.NS 2023-08-21..2023-09-07", "TCS.NS 2005-01-01..2023-09-07"}, src.asked); diff != "" {
		t.Fatalf("asked (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(weekdays("2016-01-01", 2005, 100), storedBars(t, st, "TCS")); diff != "" {
		t.Fatalf("TCS bars not halved (-want +got):\n%s", diff)
	}
	tcs, _ := st.Instrument(context.Background(), "TCS")
	if sp, _ := st.Splits(context.Background(), tcs.ID); !cmp.Equal(src.split["TCS.NS"], sp) {
		t.Fatalf("TCS splits = %+v", sp)
	}
	if e := lastLog(t, st, "TCS"); e.Status != StatusOK || !strings.Contains(e.Message, "refetched: split") {
		t.Fatalf("TCS log = %+v", e)
	}
}

// A 200 with only part of the history must not replace the full one.
func TestRefetchMissingStoredBarsKeepsHistory(t *testing.T) {
	full := weekdays("2016-01-01", 2000, 200)
	gappy := func(bars []market.Bar) []market.Bar {
		return append(append([]market.Bar{}, bars[:800]...), bars[1000:]...)
	}
	for name, partial := range map[string][]market.Bar{
		"only the last year": weekdays("2016-01-01", 2000, 100)[1750:],
		"a gap":              gappy(weekdays("2016-01-01", 2000, 100)),
	} {
		t.Run(name, func(t *testing.T) {
			src := &fakeSource{bars: map[string][]market.Bar{"TCS.NS": full, "^NSEI": weekdays("2016-01-01", 2000, 21000)}}
			st := backfilled(t, src, "2023-08-31")
			src.bars["TCS.NS"] = partial // halved, so an update refetches

			for mode, ingest := range map[string]func(context.Context, *data.Store, data.Source, Options) (Summary, error){
				"backfill": Backfill, "update": Update,
			} {
				sum, err := ingest(context.Background(), st, src, optsTo("2023-08-31", "TCS"))
				if err != nil {
					t.Fatal(err)
				}
				if !cmp.Equal([]string{"TCS"}, sum.Failed) {
					t.Errorf("%s: failed = %v, want TCS", mode, sum.Failed)
				}
				if diff := cmp.Diff(full, storedBars(t, st, "TCS")); diff != "" {
					t.Fatalf("%s: stored history changed (-want +got):\n%s", mode, diff)
				}
				if log := lastLog(t, st, "TCS"); log.Status != StatusError || !strings.Contains(log.Message, "stored bars") {
					t.Errorf("%s: log = %+v, want an error about the stored bars", mode, log)
				}
			}
		})
	}
}

// Yahoo drops the odd row; that alone must not block a refetch.
func TestRefetchToleratesAFewMissingBars(t *testing.T) {
	src := &fakeSource{bars: map[string][]market.Bar{"TCS.NS": weekdays("2016-01-01", 2000, 200), "^NSEI": weekdays("2016-01-01", 2000, 21000)}}
	st := backfilled(t, src, "2023-08-31")
	halved := weekdays("2016-01-01", 2000, 100)
	src.bars["TCS.NS"] = append(append([]market.Bar{}, halved[:500]...), halved[503:]...)
	sum, err := Update(context.Background(), st, src, optsTo("2023-08-31", "TCS"))
	if err != nil || len(sum.Failed) != 0 {
		t.Fatalf("failed = %v, err = %v; want a clean refetch", sum.Failed, err)
	}
	if diff := cmp.Diff(src.bars["TCS.NS"], storedBars(t, st, "TCS")); diff != "" {
		t.Fatalf("(-want +got):\n%s", diff)
	}
}

// at is a moment on a date in IST, e.g. at(t, "2026-11-18 11:00").
func at(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.ParseInLocation("2006-01-02 15:04", s, time.FixedZone("IST", 19800))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// An ingest at 11:00 on a Wednesday whose evening run is missed must not
// leave Wednesday's part-day bar standing as final on Thursday morning.
func TestMorningRunReplacesABarSeenDuringMarketHours(t *testing.T) {
	ctx := context.Background()
	partial := func(c float64) []market.Bar {
		bars := weekdays("2026-11-02", 13, c) // through Wednesday 2026-11-18
		bars[12].Volume = 100
		return bars
	}
	src := &fakeSource{bars: map[string][]market.Bar{"^NSEI": partial(24000), "TCS.NS": partial(4000)}}
	st := openStore(t)
	o := optsTo("2026-11-18", "TCS")
	o.Now = at(t, "2026-11-18 11:00")
	if _, err := Backfill(ctx, st, src, o); err != nil {
		t.Fatal(err)
	}

	need, reason, err := NeedsUpdate(ctx, st, "NIFTY50", "2026-11-19")
	if err != nil || !need || !strings.Contains(reason, "2026-11-18") {
		t.Fatalf("Thursday morning: NeedsUpdate = %v (%s), %v; want run for Wednesday", need, reason, err)
	}

	src.bars["^NSEI"], src.bars["TCS.NS"] = weekdays("2026-11-02", 13, 24000), weekdays("2026-11-02", 13, 4000)
	o.To, o.Now = "2026-11-19", at(t, "2026-11-19 08:00")
	if _, err := Update(ctx, st, src, o); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(weekdays("2026-11-02", 13, 4000), storedBars(t, st, "TCS")); diff != "" {
		t.Fatalf("TCS bars (-want +got):\n%s", diff)
	}
}

func TestTodaysBarIsStoredOnlyOnceFinal(t *testing.T) {
	for _, tc := range []struct {
		name string
		now  time.Time
		want market.Date
	}{
		{"before the open", at(t, "2026-11-18 08:00"), "2026-11-17"},
		{"before the quotes settle", at(t, "2026-11-18 15:59"), "2026-11-17"},
		{"after the quotes settle", at(t, "2026-11-18 16:00"), "2026-11-18"},
		{"market hours on a UTC clock", at(t, "2026-11-18 11:00").UTC(), "2026-11-17"},
		{"past midnight IST, still the 18th in UTC", at(t, "2026-11-19 00:30").UTC(), "2026-11-18"},
	} {
		for mode, ingest := range map[string]func(context.Context, *data.Store, data.Source, Options) (Summary, error){
			"backfill": Backfill, "update": Update,
		} {
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				src := &fakeSource{bars: map[string][]market.Bar{
					"^NSEI": weekdays("2026-11-02", 13, 24000), "TCS.NS": weekdays("2026-11-02", 13, 4000),
				}}
				st := backfilled(t, src, "2026-11-13")
				o := optsTo("2026-11-18", "TCS")
				o.Now = tc.now
				sum, err := ingest(context.Background(), st, src, o)
				if err != nil {
					t.Fatal(err)
				}
				bars := storedBars(t, st, "TCS")
				if got := bars[len(bars)-1].Date; got != tc.want || sum.AsOf != tc.want {
					t.Fatalf("last TCS bar %s, as of %s; want %s", got, sum.AsOf, tc.want)
				}
			})
		}
	}
}

// A stock listed today has only a part-day bar before 16:00: it waits for
// its first final bar, and hasn't failed.
func TestStockListedTodayWaitsForItsFirstFinalBar(t *testing.T) {
	for mode, ingest := range map[string]func(context.Context, *data.Store, data.Source, Options) (Summary, error){
		"backfill": Backfill, "update": Update,
	} {
		t.Run(mode, func(t *testing.T) {
			src := &fakeSource{bars: map[string][]market.Bar{
				"^NSEI": weekdays("2026-11-02", 13, 24000), "NEW.NS": weekdays("2026-11-18", 1, 500),
			}}
			st := openStore(t)
			o := optsTo("2026-11-18", "NEW")
			o.Now = at(t, "2026-11-18 11:00")
			sum, err := ingest(context.Background(), st, src, o)
			if err != nil {
				t.Fatal(err)
			}
			if len(sum.Failed) != 0 || !cmp.Equal([]string{"NEW"}, sum.Behind) {
				t.Errorf("failed %v, behind %v; want none failed and NEW behind", sum.Failed, sum.Behind)
			}
			if got := storedBars(t, st, "NEW"); len(got) != 0 {
				t.Errorf("stored %v, want nothing", got)
			}
			if e := lastLog(t, st, "NEW"); e.Status != StatusOK || !strings.Contains(e.Message, "no final bar yet") {
				t.Errorf("log = %+v", e)
			}
		})
	}
}

// Only today's bar is still a failure where more was expected: for the
// benchmark, which dates the data, and for a stock with stored history.
func TestOnlyTodaysBarFailsWhereHistoryIsExpected(t *testing.T) {
	today := weekdays("2026-11-18", 1, 100)
	full := weekdays("2026-11-02", 13, 100)
	for _, tc := range []struct {
		name       string
		nsei, tcs  []market.Bar
		wantFailed []string
	}{
		{"benchmark", today, full, []string{"^NSEI"}},
		{"stock with history", full, today, []string{"TCS"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := &fakeSource{bars: map[string][]market.Bar{"^NSEI": full, "TCS.NS": full}}
			st := openStore(t)
			if tc.name == "stock with history" {
				st = backfilled(t, src, "2026-11-13")
			}
			src.bars["^NSEI"], src.bars["TCS.NS"] = tc.nsei, tc.tcs
			o := optsTo("2026-11-18", "TCS")
			o.Now = at(t, "2026-11-18 11:00")
			sum, err := Backfill(context.Background(), st, src, o)
			if err != nil {
				t.Fatal(err)
			}
			if !cmp.Equal(tc.wantFailed, sum.Failed) {
				t.Errorf("failed %v, want %v", sum.Failed, tc.wantFailed)
			}
		})
	}
}
