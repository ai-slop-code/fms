package api

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/lubosbabjak/fms/backend/internal/auth"
	"github.com/lubosbabjak/fms/backend/internal/loan"
	"github.com/lubosbabjak/fms/backend/internal/store"
)

type scheduleResponse struct {
	Summary       loan.Summary         `json:"summary"`
	Rows          []loan.ScheduleRow   `json:"rows"`
	RefixOverview []loan.RefixOverview `json:"refix_overview,omitempty"`
}

// getLoanSchedule computes a loan/mortgage's amortization schedule online
// (06-loans-and-mortgages §6). It loads the term, refix periods and actual
// posted extra repayments from the tenant DB, then derives the schedule with
// the pure internal/loan engine. Read-only: no audit, no privileged write.
func (s *Server) getLoanSchedule(w http.ResponseWriter, r *http.Request) {
	h := auth.Tenant(r.Context())
	if h == nil {
		WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	productUUID := r.PathValue("product_uuid")
	if productUUID == "" {
		WriteError(w, http.StatusBadRequest, "product_uuid is required")
		return
	}

	st := store.NewStore(h.DB)
	term, err := st.GetLoanTerm(r.Context(), productUUID)
	if errors.Is(err, store.ErrNotFound) {
		WriteError(w, http.StatusNotFound, "loan term not found")
		return
	}
	if err != nil {
		s.Log.Error("get loan term failed", "error", err)
		WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}

	refixes, err := st.ListRefixPeriods(r.Context(), productUUID)
	if err != nil {
		s.Log.Error("list refix periods failed", "error", err)
		WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	payments, err := st.ListExtraLoanPayments(r.Context(), productUUID)
	if err != nil {
		s.Log.Error("list loan payments failed", "error", err)
		WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	allPayments, err := st.ListLoanPayments(r.Context(), productUUID)
	if err != nil {
		s.Log.Error("list all loan payments failed", "error", err)
		WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}

	inputs, err := buildLoanInputs(term, refixes, payments)
	if err != nil {
		WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	rows, summary, err := loan.BuildSchedule(inputs)
	if err != nil {
		WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	summary.CurrentRefixEndDate = currentRefixEndDate(refixes, time.Now().UTC())
	refixOverview, err := buildRefixOverview(refixes, allPayments, rows)
	if err != nil {
		WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	WriteJSON(w, http.StatusOK, scheduleResponse{Summary: summary, Rows: rows, RefixOverview: refixOverview})
}

func currentRefixEndDate(refixes []store.RefixPeriod, asOf time.Time) *time.Time {
	if len(refixes) == 0 {
		return nil
	}
	for _, refix := range refixes {
		from, err := parseLoanDate(refix.FromDate)
		if err != nil {
			continue
		}
		to, err := parseLoanDate(refix.ToDate)
		if err != nil {
			continue
		}
		if (asOf.Equal(from) || asOf.After(from)) && asOf.Before(to) {
			end := to
			return &end
		}
	}
	for _, refix := range refixes {
		from, err := parseLoanDate(refix.FromDate)
		if err != nil {
			continue
		}
		if from.After(asOf) {
			to, err := parseLoanDate(refix.ToDate)
			if err != nil {
				continue
			}
			end := to
			return &end
		}
	}
	return nil
}

func buildRefixOverview(refixes []store.RefixPeriod, payments []store.LoanPayment, rows []loan.ScheduleRow) ([]loan.RefixOverview, error) {
	if len(refixes) == 0 {
		return nil, nil
	}
	ratePeriods := make([]loan.RatePeriod, 0, len(refixes))
	actual := make([]loan.ActualPayment, 0, len(payments))
	for _, refix := range refixes {
		from, err := parseLoanDate(refix.FromDate)
		if err != nil {
			return nil, errors.New("invalid refix from_date")
		}
		to, err := parseLoanDate(refix.ToDate)
		if err != nil {
			return nil, errors.New("invalid refix to_date")
		}
		ratePeriods = append(ratePeriods, loan.RatePeriod{From: from, To: to, AnnualRateBps: refix.AnnualRateBps})
	}
	for _, payment := range payments {
		date, err := parseLoanDate(payment.BookedAt)
		if err != nil {
			continue
		}
		actual = append(actual, loan.ActualPayment{
			Date:           date,
			PrincipalCents: nullInt64Value(payment.PrincipalCents),
			InterestCents:  nullInt64Value(payment.InterestCents),
		})
	}
	return loan.BuildRefixOverview(ratePeriods, rows, actual, time.Now().UTC()), nil
}

func nullInt64Value(value sql.NullInt64) int64 {
	if !value.Valid {
		return 0
	}
	return value.Int64
}

// buildLoanInputs assembles the engine inputs: the rate timeline from the
// term's fixed rate and any mortgage refix periods, plus the actual extra
// repayments as engine ExtraPayments.
func buildLoanInputs(term store.LoanTerm, refixes []store.RefixPeriod, payments []store.LoanPayment) (loan.Inputs, error) {
	start, err := parseLoanDate(term.StartDate)
	if err != nil {
		return loan.Inputs{}, errors.New("invalid start_date")
	}

	var rates []loan.RatePeriod
	if len(refixes) > 0 {
		for _, rf := range refixes {
			from, err := parseLoanDate(rf.FromDate)
			if err != nil {
				return loan.Inputs{}, errors.New("invalid refix from_date")
			}
			to, err := parseLoanDate(rf.ToDate)
			if err != nil {
				return loan.Inputs{}, errors.New("invalid refix to_date")
			}
			rates = append(rates, loan.RatePeriod{From: from, To: to, AnnualRateBps: rf.AnnualRateBps})
		}
		// Fallback rate covers the gap before the first refix begins.
		if term.AnnualRateBps.Valid && start.Before(rates[0].From) {
			rates = append([]loan.RatePeriod{{
				From: start, To: rates[0].From, AnnualRateBps: int(term.AnnualRateBps.Int64),
			}}, rates...)
		}
	} else {
		rate := 0
		if term.AnnualRateBps.Valid {
			rate = int(term.AnnualRateBps.Int64)
		}
		rates = []loan.RatePeriod{{From: start, AnnualRateBps: rate}}
	}

	var extras []loan.ExtraPayment
	for _, pay := range payments {
		date, err := parseLoanDate(pay.BookedAt)
		if err != nil {
			continue
		}
		amount := pay.AmountCents
		if pay.PrincipalCents.Valid {
			amount = pay.PrincipalCents.Int64
		}
		extras = append(extras, loan.ExtraPayment{Date: date, AmountCents: amount})
	}

	paymentDay := 0
	if term.PaymentDay.Valid {
		paymentDay = int(term.PaymentDay.Int64)
	}

	return loan.Inputs{
		PrincipalCents: term.PrincipalCents,
		TermMonths:     term.TermMonths,
		StartDate:      start,
		Method:         loan.Method(term.Amortization),
		PaymentDay:     paymentDay,
		Rates:          rates,
		ExtraPayments:  extras,
		AsOf:           time.Now().UTC(),
	}, nil
}

// parseLoanDate accepts an RFC3339 date ("2006-01-02") or a full RFC3339
// timestamp, returning a UTC date.
func parseLoanDate(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t.UTC(), nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, err
	}
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC), nil
}
