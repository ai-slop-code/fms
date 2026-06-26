// Package loan is the pure amortization engine for the loan/mortgage feature
// (06-loans-and-mortgages §4). It has no HTTP or DB imports (mirroring the
// isolation of internal/crypto) so it is fully unit-testable: callers pass plain
// inputs and receive a derived schedule + summary. All money is integer cents
// and all rates are integer basis points — no floats are persisted.
package loan

import (
	"errors"
	"math"
	"sort"
	"time"
)

// Method is the amortization method.
type Method string

const (
	// Annuity keeps the periodic payment level; the principal share grows over time.
	Annuity Method = "annuity"
	// Linear keeps the principal share level; the payment declines over time.
	Linear Method = "linear"
)

// RatePeriod is an effective annual rate (basis points) over a half-open date
// window [From, To). A zero To means open-ended (covers everything from From on).
type RatePeriod struct {
	From          time.Time
	To            time.Time
	AnnualRateBps int
}

// ExtraPayment is an early/additional principal repayment on a given date.
type ExtraPayment struct {
	Date        time.Time
	AmountCents int64
}

// Inputs fully describe a loan for schedule generation.
type Inputs struct {
	PrincipalCents int64
	TermMonths     int
	StartDate      time.Time
	Method         Method
	PaymentDay     int // 1..28; 0 uses the StartDate day
	Rates          []RatePeriod
	ExtraPayments  []ExtraPayment
	// AsOf anchors the "current" figures in Summary (outstanding, rate, monthly
	// payment). Zero means "before the first payment" (outstanding == principal).
	AsOf time.Time
}

// ScheduleRow is one amortization period.
type ScheduleRow struct {
	Period         int       `json:"period"`
	Date           time.Time `json:"date"`
	PaymentCents   int64     `json:"payment_cents"`
	PrincipalCents int64     `json:"principal_cents"`
	InterestCents  int64     `json:"interest_cents"`
	ExtraCents     int64     `json:"extra_cents"`
	BalanceCents   int64     `json:"balance_cents"`
	AnnualRateBps  int       `json:"annual_rate_bps"`
}

// Summary aggregates the schedule into the headline figures the UI shows.
type Summary struct {
	OriginalPrincipalCents  int64      `json:"original_principal_cents"`
	MonthlyPaymentCents     int64      `json:"monthly_payment_cents"`
	PayoffDate              time.Time  `json:"payoff_date"`
	TotalInterestCents      int64      `json:"total_interest_cents"`
	CurrentOutstandingCents int64      `json:"current_outstanding_cents"`
	CurrentRateBps          int        `json:"current_rate_bps"`
	AverageRateBps          int        `json:"average_rate_bps"`
	NextInstallmentDate     *time.Time `json:"next_installment_date,omitempty"`
	CurrentRefixEndDate     *time.Time `json:"current_refix_end_date,omitempty"`
}

// ActualPayment is a booked repayment used for refix actual totals.
type ActualPayment struct {
	Date           time.Time
	PrincipalCents int64
	InterestCents  int64
}

// RefixOverview summarizes one mortgage refix window.
type RefixOverview struct {
	FromDate                time.Time `json:"from_date"`
	ToDate                  time.Time `json:"to_date"`
	AnnualRateBps           int       `json:"annual_rate_bps"`
	MonthsInEffect          int       `json:"months_in_effect"`
	ScheduledPaymentCents   int64     `json:"scheduled_payment_cents"`
	PlannedPrincipalCents   int64     `json:"planned_principal_cents"`
	PlannedInterestCents    int64     `json:"planned_interest_cents"`
	RemainingPrincipalCents int64     `json:"remaining_principal_cents"`
	PrincipalPaidBps        int       `json:"principal_paid_bps"`
	ActualPrincipalCents    int64     `json:"actual_principal_cents"`
	ActualInterestCents     int64     `json:"actual_interest_cents"`
}

// ErrInvalidInputs is returned (wrapped) when the inputs fail validation.
var ErrInvalidInputs = errors.New("loan: invalid inputs")

// maxPeriods caps the schedule loop so a degenerate input (e.g. interest-only
// where principal never amortizes) cannot spin forever.
const maxPeriods = 1200

// BuildSchedule derives the full amortization schedule and the summary.
//
// Annuity recomputes the level payment on the remaining balance and remaining
// term at each rate change (refix). Linear keeps a fixed principal share.
// Extra payments reduce principal on their date and, by keeping the payment
// constant, shorten the term (earlier payoff). Per-period interest uses
// banker's rounding; the final period absorbs the remainder so the balance
// lands exactly at zero.
func BuildSchedule(in Inputs) ([]ScheduleRow, Summary, error) {
	if err := validate(in); err != nil {
		return nil, Summary{}, err
	}

	rates := append([]RatePeriod(nil), in.Rates...)
	sort.Slice(rates, func(i, j int) bool { return rates[i].From.Before(rates[j].From) })

	extras := append([]ExtraPayment(nil), in.ExtraPayments...)
	sort.Slice(extras, func(i, j int) bool { return extras[i].Date.Before(extras[j].Date) })

	linearPrincipal := bankersRound(float64(in.PrincipalCents) / float64(in.TermMonths))

	var rows []ScheduleRow
	balance := in.PrincipalCents
	var totalInterest int64
	payment := int64(0)
	prevRateBps := -1
	prevDate := in.StartDate
	extraIdx := 0

	for period := 1; period <= maxPeriods && balance > 0; period++ {
		date := paymentDate(in.StartDate, in.PaymentDay, period)
		rateBps := rateAt(rates, date)
		r := monthlyRate(rateBps)
		remainingMonths := in.TermMonths - (period - 1)
		if remainingMonths < 1 {
			remainingMonths = 1
		}

		interest := bankersRound(float64(balance) * r)

		var principalPortion int64
		switch in.Method {
		case Linear:
			principalPortion = linearPrincipal
		default: // Annuity
			if rateBps != prevRateBps {
				payment = annuityPayment(balance, r, remainingMonths)
			}
			principalPortion = payment - interest
		}
		if principalPortion < 0 {
			principalPortion = 0
		}

		// Extra repayments dated in (prevDate, date] fold into this period.
		var extra int64
		for extraIdx < len(extras) &&
			!extras[extraIdx].Date.After(date) &&
			extras[extraIdx].Date.After(prevDate) {
			extra += extras[extraIdx].AmountCents
			extraIdx++
		}

		// Final period absorbs the rounding remainder so the balance hits 0.
		if principalPortion+extra >= balance {
			principalPortion = balance - extra
			if principalPortion < 0 {
				// The extra alone clears the balance; cap it to what remains.
				extra = balance
				principalPortion = 0
			}
		}

		balance -= principalPortion + extra
		if balance < 0 {
			balance = 0
		}
		totalInterest += interest

		rows = append(rows, ScheduleRow{
			Period:         period,
			Date:           date,
			PaymentCents:   principalPortion + interest,
			PrincipalCents: principalPortion,
			InterestCents:  interest,
			ExtraCents:     extra,
			BalanceCents:   balance,
			AnnualRateBps:  rateBps,
		})

		prevRateBps = rateBps
		prevDate = date
	}

	return rows, summarize(rows, in), nil
}

func summarize(rows []ScheduleRow, in Inputs) Summary {
	if len(rows) == 0 {
		return Summary{CurrentOutstandingCents: in.PrincipalCents}
	}

	var totalInterest, rateSum int64
	for _, row := range rows {
		totalInterest += row.InterestCents
		rateSum += int64(row.AnnualRateBps)
	}
	avgRate := int(bankersRound(float64(rateSum) / float64(len(rows))))

	sum := Summary{
		OriginalPrincipalCents:  in.PrincipalCents,
		PayoffDate:              rows[len(rows)-1].Date,
		TotalInterestCents:      totalInterest,
		AverageRateBps:          avgRate,
		CurrentOutstandingCents: in.PrincipalCents,
		CurrentRateBps:          rows[0].AnnualRateBps,
		MonthlyPaymentCents:     rows[0].PaymentCents,
	}

	// "Current" figures anchor on AsOf: outstanding is the balance after the
	// last elapsed period, the rate/payment are the next upcoming period's.
	lastElapsed := time.Time{}
	for _, row := range rows {
		if !in.AsOf.IsZero() && !row.Date.After(in.AsOf) {
			sum.CurrentOutstandingCents = row.BalanceCents
			sum.CurrentRateBps = row.AnnualRateBps
			lastElapsed = row.Date
		}
	}
	// Extra repayments dated after the last elapsed scheduled payment but on or
	// before AsOf have already lowered the real outstanding, even though the
	// engine folds them into the next scheduled period's row. Reflect them so
	// the headline outstanding drops the moment the payment is recorded.
	if !in.AsOf.IsZero() {
		for _, ex := range in.ExtraPayments {
			if ex.Date.After(lastElapsed) && !ex.Date.After(in.AsOf) {
				sum.CurrentOutstandingCents -= ex.AmountCents
			}
		}
		if sum.CurrentOutstandingCents < 0 {
			sum.CurrentOutstandingCents = 0
		}
	}
	for _, row := range rows {
		if in.AsOf.IsZero() || row.Date.After(in.AsOf) {
			sum.MonthlyPaymentCents = row.PaymentCents
			sum.CurrentRateBps = row.AnnualRateBps
			nextDate := row.Date
			sum.NextInstallmentDate = &nextDate
			break
		}
	}
	if sum.NextInstallmentDate == nil {
		lastDate := rows[len(rows)-1].Date
		sum.NextInstallmentDate = &lastDate
	}
	return sum
}

// BuildRefixOverview derives planned and actual totals for each refix window.
func BuildRefixOverview(periods []RatePeriod, rows []ScheduleRow, payments []ActualPayment, asOf time.Time) []RefixOverview {
	if len(periods) == 0 {
		return nil
	}
	out := make([]RefixOverview, 0, len(periods))
	for _, period := range periods {
		item := RefixOverview{FromDate: period.From, ToDate: period.To, AnnualRateBps: period.AnnualRateBps}
		for _, row := range rows {
			if row.Date.Before(period.From) {
				continue
			}
			if !period.To.IsZero() && !row.Date.Before(period.To) {
				continue
			}
			item.MonthsInEffect++
			if item.ScheduledPaymentCents == 0 {
				item.ScheduledPaymentCents = row.PaymentCents
			}
			item.PlannedPrincipalCents += row.PrincipalCents + row.ExtraCents
			item.PlannedInterestCents += row.InterestCents
			item.RemainingPrincipalCents = row.BalanceCents
		}
		startPrincipal := item.PlannedPrincipalCents + item.RemainingPrincipalCents
		if startPrincipal > 0 {
			item.PrincipalPaidBps = int(bankersRound(float64(item.PlannedPrincipalCents) * 10000 / float64(startPrincipal)))
		}
		for _, payment := range payments {
			if payment.Date.Before(period.From) {
				continue
			}
			if !period.To.IsZero() && !payment.Date.Before(period.To) {
				continue
			}
			item.ActualPrincipalCents += payment.PrincipalCents
			item.ActualInterestCents += payment.InterestCents
		}
		if !asOf.IsZero() && !period.To.IsZero() && period.To.Before(asOf) {
			out = append(out, item)
			continue
		}
		out = append(out, item)
	}
	return out
}

func validate(in Inputs) error {
	if in.PrincipalCents <= 0 {
		return errors.Join(ErrInvalidInputs, errors.New("principal_cents must be > 0"))
	}
	if in.TermMonths <= 0 {
		return errors.Join(ErrInvalidInputs, errors.New("term_months must be > 0"))
	}
	if in.Method != Annuity && in.Method != Linear {
		return errors.Join(ErrInvalidInputs, errors.New("method must be annuity or linear"))
	}
	if in.PaymentDay < 0 || in.PaymentDay > 28 {
		return errors.Join(ErrInvalidInputs, errors.New("payment_day must be between 0 and 28"))
	}
	if len(in.Rates) == 0 {
		return errors.Join(ErrInvalidInputs, errors.New("at least one rate period is required"))
	}
	sorted := append([]RatePeriod(nil), in.Rates...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].From.Before(sorted[j].From) })
	for i, p := range sorted {
		if p.AnnualRateBps < 0 {
			return errors.Join(ErrInvalidInputs, errors.New("annual_rate_bps must be >= 0"))
		}
		if !p.To.IsZero() && !p.From.Before(p.To) {
			return errors.Join(ErrInvalidInputs, errors.New("rate period from must precede to"))
		}
		if i > 0 {
			prev := sorted[i-1]
			if !prev.To.IsZero() && prev.To.After(p.From) {
				return errors.Join(ErrInvalidInputs, errors.New("rate periods must not overlap"))
			}
		}
	}
	return nil
}

// rateAt returns the effective annual rate (bps) for a date: the period whose
// [From, To) window covers it; clamped to the first/last period otherwise.
func rateAt(rates []RatePeriod, date time.Time) int {
	for _, p := range rates {
		if !date.Before(p.From) && (p.To.IsZero() || date.Before(p.To)) {
			return p.AnnualRateBps
		}
	}
	if date.Before(rates[0].From) {
		return rates[0].AnnualRateBps
	}
	return rates[len(rates)-1].AnnualRateBps
}

func monthlyRate(bps int) float64 { return float64(bps) / 10000.0 / 12.0 }

// annuityPayment is M = P·r / (1 − (1+r)^−n), rounded to whole cents. With a
// zero rate it degrades to straight-line P/n.
func annuityPayment(balance int64, r float64, n int) int64 {
	if r == 0 {
		return bankersRound(float64(balance) / float64(n))
	}
	factor := 1 - math.Pow(1+r, float64(-n))
	return bankersRound(float64(balance) * r / factor)
}

// paymentDate returns the date of the period-th payment: StartDate advanced by
// `period` months, on PaymentDay (clamped to a safe 1..28 day-of-month).
func paymentDate(start time.Time, paymentDay, period int) time.Time {
	day := paymentDay
	if day < 1 {
		day = start.Day()
	}
	if day > 28 {
		day = 28
	}
	y, m := start.Year(), int(start.Month())
	total := m - 1 + period
	y += total / 12
	m = total%12 + 1
	return time.Date(y, time.Month(m), day, 0, 0, 0, 0, time.UTC)
}

// bankersRound rounds half to even (banker's rounding) to the nearest integer.
func bankersRound(v float64) int64 {
	return int64(math.RoundToEven(v))
}
