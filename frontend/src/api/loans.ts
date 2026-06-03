import { api } from './http'

/** One amortization row (06-loans-and-mortgages §6). */
export interface ScheduleRow {
  period: number
  date: string
  payment_cents: number
  principal_cents: number
  interest_cents: number
  extra_cents: number
  balance_cents: number
  annual_rate_bps: number
}

/** Headline figures for a loan/mortgage (06-loans-and-mortgages §6). */
export interface LoanSummary {
  monthly_payment_cents: number
  payoff_date: string
  total_interest_cents: number
  current_outstanding_cents: number
  current_rate_bps: number
  average_rate_bps: number
}

export interface LoanSchedule {
  summary: LoanSummary
  rows: ScheduleRow[]
}

/** Fetches a server-computed amortization schedule (online only). */
export async function fetchLoanSchedule(productUUID: string): Promise<LoanSchedule> {
  return api<LoanSchedule>(`/loans/${encodeURIComponent(productUUID)}/schedule`)
}
