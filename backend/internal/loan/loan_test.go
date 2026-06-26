package loan_test

import (
	"testing"
	"time"

	"github.com/lubosbabjak/fms/backend/internal/loan"
)

func date(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t.UTC()
}

// TestAnnuityKnownReference checks the level payment against the standard
// closed-form annuity value: 100 000 € at 4.50 % over 240 months ≈ 632.65 €.
func TestAnnuityKnownReference(t *testing.T) {
	rows, sum, err := loan.BuildSchedule(loan.Inputs{
		PrincipalCents: 10_000_000,
		TermMonths:     240,
		StartDate:      date("2026-01-01"),
		Method:         loan.Annuity,
		Rates:          []loan.RatePeriod{{From: date("2026-01-01"), AnnualRateBps: 450}},
	})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if len(rows) != 240 {
		t.Fatalf("expected 240 rows, got %d", len(rows))
	}
	// First payment should be ~632.65 €. Allow ±1 cent for rounding.
	if got := rows[0].PaymentCents; got < 63264 || got > 63266 {
		t.Fatalf("first payment = %d cents, want ~63265", got)
	}
	if rows[len(rows)-1].BalanceCents != 0 {
		t.Fatalf("final balance = %d, want 0", rows[len(rows)-1].BalanceCents)
	}
	if sum.MonthlyPaymentCents < 63264 || sum.MonthlyPaymentCents > 63266 {
		t.Fatalf("summary monthly = %d, want ~63265", sum.MonthlyPaymentCents)
	}
	if sum.TotalInterestCents <= 0 {
		t.Fatalf("expected positive total interest, got %d", sum.TotalInterestCents)
	}
	if sum.AverageRateBps != 450 {
		t.Fatalf("average rate = %d, want 450", sum.AverageRateBps)
	}
	if sum.OriginalPrincipalCents != 10_000_000 {
		t.Fatalf("original principal = %d, want 10000000", sum.OriginalPrincipalCents)
	}
	if sum.NextInstallmentDate == nil || !sum.NextInstallmentDate.Equal(rows[0].Date) {
		t.Fatalf("next installment date = %v, want %v", sum.NextInstallmentDate, rows[0].Date)
	}
}

// TestLinearSchedule verifies the linear method: a fixed principal share and a
// declining payment.
func TestLinearSchedule(t *testing.T) {
	rows, _, err := loan.BuildSchedule(loan.Inputs{
		PrincipalCents: 1_200_000,
		TermMonths:     12,
		StartDate:      date("2026-01-01"),
		Method:         loan.Linear,
		Rates:          []loan.RatePeriod{{From: date("2026-01-01"), AnnualRateBps: 600}},
	})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if len(rows) != 12 {
		t.Fatalf("expected 12 rows, got %d", len(rows))
	}
	// Principal share is constant 100 000 cents (1.2m / 12) except the final
	// remainder-absorbing period.
	for i := 0; i < len(rows)-1; i++ {
		if rows[i].PrincipalCents != 100_000 {
			t.Fatalf("row %d principal = %d, want 100000", i, rows[i].PrincipalCents)
		}
	}
	// Payment declines as the balance shrinks.
	if !(rows[0].PaymentCents > rows[len(rows)-1].PaymentCents) {
		t.Fatalf("expected declining payment, first=%d last=%d",
			rows[0].PaymentCents, rows[len(rows)-1].PaymentCents)
	}
	if rows[len(rows)-1].BalanceCents != 0 {
		t.Fatalf("final balance = %d, want 0", rows[len(rows)-1].BalanceCents)
	}
}

// TestRefixRecomputesPayment checks that an annuity payment is recomputed on the
// remaining balance/term at a refix boundary, and the average rate is
// time-weighted.
func TestRefixRecomputesPayment(t *testing.T) {
	rows, sum, err := loan.BuildSchedule(loan.Inputs{
		PrincipalCents: 12_000_000,
		TermMonths:     240,
		StartDate:      date("2026-01-01"),
		Method:         loan.Annuity,
		Rates: []loan.RatePeriod{
			{From: date("2026-01-01"), To: date("2031-01-01"), AnnualRateBps: 300},
			{From: date("2031-01-01"), AnnualRateBps: 600},
		},
	})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	// Payment in the first (3%) period differs from the post-refix (6%) period.
	var pre, post int64
	for _, row := range rows {
		if row.AnnualRateBps == 300 {
			pre = row.PaymentCents
		}
		if row.AnnualRateBps == 600 && post == 0 {
			post = row.PaymentCents
		}
	}
	if pre == 0 || post == 0 || pre == post {
		t.Fatalf("expected distinct pre/post-refix payments, pre=%d post=%d", pre, post)
	}
	if post <= pre {
		t.Fatalf("expected higher payment after rate rise, pre=%d post=%d", pre, post)
	}
	// 60 months at 300 bps then 180 months at 600 bps → weighted ~525 bps.
	if sum.AverageRateBps < 510 || sum.AverageRateBps > 540 {
		t.Fatalf("average rate = %d, want ~525", sum.AverageRateBps)
	}
	if rows[len(rows)-1].BalanceCents != 0 {
		t.Fatalf("final balance = %d, want 0", rows[len(rows)-1].BalanceCents)
	}
}

// TestExtraPaymentShortensTerm verifies an extra repayment shortens the term and
// cuts total interest versus the baseline, landing exactly on zero.
func TestExtraPaymentShortensTerm(t *testing.T) {
	base := loan.Inputs{
		PrincipalCents: 10_000_000,
		TermMonths:     240,
		StartDate:      date("2026-01-01"),
		Method:         loan.Annuity,
		Rates:          []loan.RatePeriod{{From: date("2026-01-01"), AnnualRateBps: 450}},
	}
	baseRows, baseSum, err := loan.BuildSchedule(base)
	if err != nil {
		t.Fatalf("base build: %v", err)
	}

	withExtra := base
	withExtra.ExtraPayments = []loan.ExtraPayment{
		{Date: date("2027-01-15"), AmountCents: 2_000_000},
	}
	extraRows, extraSum, err := loan.BuildSchedule(withExtra)
	if err != nil {
		t.Fatalf("extra build: %v", err)
	}

	if len(extraRows) >= len(baseRows) {
		t.Fatalf("expected shorter term with extra payment, base=%d extra=%d",
			len(baseRows), len(extraRows))
	}
	if extraSum.TotalInterestCents >= baseSum.TotalInterestCents {
		t.Fatalf("expected less interest with extra payment, base=%d extra=%d",
			baseSum.TotalInterestCents, extraSum.TotalInterestCents)
	}
	if extraRows[len(extraRows)-1].BalanceCents != 0 {
		t.Fatalf("final balance = %d, want 0", extraRows[len(extraRows)-1].BalanceCents)
	}
}

// TestValidationErrors covers the rejected input shapes.
func TestValidationErrors(t *testing.T) {
	cases := []loan.Inputs{
		{PrincipalCents: 0, TermMonths: 12, StartDate: date("2026-01-01"), Method: loan.Annuity,
			Rates: []loan.RatePeriod{{From: date("2026-01-01"), AnnualRateBps: 100}}},
		{PrincipalCents: 1000, TermMonths: 0, StartDate: date("2026-01-01"), Method: loan.Annuity,
			Rates: []loan.RatePeriod{{From: date("2026-01-01"), AnnualRateBps: 100}}},
		{PrincipalCents: 1000, TermMonths: 12, StartDate: date("2026-01-01"), Method: "weird",
			Rates: []loan.RatePeriod{{From: date("2026-01-01"), AnnualRateBps: 100}}},
		{PrincipalCents: 1000, TermMonths: 12, StartDate: date("2026-01-01"), Method: loan.Annuity},
		{PrincipalCents: 1000, TermMonths: 12, StartDate: date("2026-01-01"), Method: loan.Annuity,
			Rates: []loan.RatePeriod{
				{From: date("2026-01-01"), To: date("2027-01-01"), AnnualRateBps: 100},
				{From: date("2026-06-01"), To: date("2028-01-01"), AnnualRateBps: 200},
			}},
	}
	for i, in := range cases {
		if _, _, err := loan.BuildSchedule(in); err == nil {
			t.Fatalf("case %d: expected error, got nil", i)
		}
	}
}

// TestCurrentFiguresAsOf checks the AsOf anchoring of the "current" summary.
func TestCurrentFiguresAsOf(t *testing.T) {
	rows, sum, err := loan.BuildSchedule(loan.Inputs{
		PrincipalCents: 1_200_000,
		TermMonths:     12,
		StartDate:      date("2026-01-01"),
		Method:         loan.Annuity,
		Rates:          []loan.RatePeriod{{From: date("2026-01-01"), AnnualRateBps: 500}},
		AsOf:           date("2026-06-15"),
	})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	// Outstanding should equal the balance after the last elapsed period (June).
	var wantOutstanding int64
	for _, row := range rows {
		if !row.Date.After(date("2026-06-15")) {
			wantOutstanding = row.BalanceCents
		}
	}
	if sum.CurrentOutstandingCents != wantOutstanding {
		t.Fatalf("current outstanding = %d, want %d", sum.CurrentOutstandingCents, wantOutstanding)
	}
	if sum.CurrentRateBps != 500 {
		t.Fatalf("current rate = %d, want 500", sum.CurrentRateBps)
	}
	var next time.Time
	for _, row := range rows {
		if row.Date.After(date("2026-06-15")) {
			next = row.Date
			break
		}
	}
	if sum.NextInstallmentDate == nil || !sum.NextInstallmentDate.Equal(next) {
		t.Fatalf("next installment date = %v, want %v", sum.NextInstallmentDate, next)
	}
}

func TestBuildRefixOverview(t *testing.T) {
	rows, _, err := loan.BuildSchedule(loan.Inputs{
		PrincipalCents: 12_000_000,
		TermMonths:     240,
		StartDate:      date("2026-01-01"),
		Method:         loan.Annuity,
		Rates: []loan.RatePeriod{
			{From: date("2026-01-01"), To: date("2029-01-01"), AnnualRateBps: 300},
			{From: date("2029-01-01"), To: date("2032-01-01"), AnnualRateBps: 450},
		},
		AsOf: date("2029-06-15"),
	})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	overview := loan.BuildRefixOverview(
		[]loan.RatePeriod{{From: date("2026-01-01"), To: date("2029-01-01"), AnnualRateBps: 300}, {From: date("2029-01-01"), To: date("2032-01-01"), AnnualRateBps: 450}},
		rows,
		[]loan.ActualPayment{{Date: date("2026-02-15"), PrincipalCents: 30_000, InterestCents: 20_000}, {Date: date("2029-03-15"), PrincipalCents: 45_000, InterestCents: 12_000}},
		date("2029-06-15"),
	)
	if len(overview) != 2 {
		t.Fatalf("overview length = %d, want 2", len(overview))
	}
	if overview[0].MonthsInEffect == 0 || overview[0].ScheduledPaymentCents == 0 {
		t.Fatalf("unexpected first overview %+v", overview[0])
	}
	if overview[0].ActualPrincipalCents != 30_000 || overview[0].ActualInterestCents != 20_000 {
		t.Fatalf("unexpected first actuals %+v", overview[0])
	}
	if overview[0].RemainingPrincipalCents <= 0 {
		t.Fatalf("expected first remaining principal, got %+v", overview[0])
	}
	if overview[0].PrincipalPaidBps <= 0 || overview[0].PrincipalPaidBps >= 10000 {
		t.Fatalf("unexpected first principal paid percent %+v", overview[0])
	}
	if overview[1].RemainingPrincipalCents >= overview[0].RemainingPrincipalCents {
		t.Fatalf("remaining principal should decrease, got first=%d second=%d", overview[0].RemainingPrincipalCents, overview[1].RemainingPrincipalCents)
	}
	if overview[1].ActualPrincipalCents != 45_000 || overview[1].ActualInterestCents != 12_000 {
		t.Fatalf("unexpected second actuals %+v", overview[1])
	}
}
