import type { LoanSchedule, LoanSummary, RefixOverviewRow, ScheduleRow } from '@/api/loans'
import type { LoanTermRow, RefixPeriodRow, TransactionRow } from '@/db/db'

interface RatePeriod {
  from: Date
  to?: Date
  annual_rate_bps: number
}

interface ExtraPayment {
  date: Date
  amount_cents: number
}

interface ActualPayment {
  date: Date
  principal_cents: number
  interest_cents: number
}

const MAX_PERIODS = 1200

export function buildLocalLoanSchedule(
  term: LoanTermRow,
  refixes: RefixPeriodRow[],
  payments: TransactionRow[],
  asOf = new Date(),
): LoanSchedule {
  const rates = buildRatePeriods(term, refixes)
  const extras = payments
    .filter((payment) => payment.deleted === 0 && payment.loan_payment_type === 'extra')
    .map((payment) => ({
      date: parseDate(payment.booked_at),
      amount_cents: payment.loan_principal_cents ?? payment.amount_cents,
    }))
    .sort((left, right) => left.date.getTime() - right.date.getTime())

  const actualPayments = payments
    .filter((payment) => payment.deleted === 0 && payment.loan_payment_type)
    .map((payment) => ({
      date: parseDate(payment.booked_at),
      principal_cents: payment.loan_principal_cents ?? 0,
      interest_cents: payment.loan_interest_cents ?? 0,
    }))
    .sort((left, right) => left.date.getTime() - right.date.getTime())

  const rows = buildScheduleRows(term, rates, extras)
  const summary = summarize(term, rows, extras, refixes, asOf)
  const refixOverview = buildRefixOverview(rates, rows, actualPayments)

  return { summary, rows, refix_overview: refixOverview }
}

function buildRatePeriods(term: LoanTermRow, refixes: RefixPeriodRow[]): RatePeriod[] {
  const start = parseDate(term.start_date)
  const explicit = refixes
    .filter((refix) => refix.deleted === 0)
    .sort((left, right) => left.from_date.localeCompare(right.from_date))
    .map((refix) => ({
      from: parseDate(refix.from_date),
      to: parseDate(refix.to_date),
      annual_rate_bps: refix.annual_rate_bps,
    }))

  if (explicit.length === 0) {
    return [{ from: start, annual_rate_bps: term.annual_rate_bps ?? 0 }]
  }

  if (term.annual_rate_bps != null && start.getTime() < explicit[0].from.getTime()) {
    return [
      { from: start, to: explicit[0].from, annual_rate_bps: term.annual_rate_bps },
      ...explicit,
    ]
  }

  return explicit
}

function buildScheduleRows(
  term: LoanTermRow,
  rates: RatePeriod[],
  extras: ExtraPayment[],
): ScheduleRow[] {
  const startDate = parseDate(term.start_date)
  const linearPrincipal = bankersRound(term.principal_cents / term.term_months)

  const rows: ScheduleRow[] = []
  let balance = term.principal_cents
  let payment = 0
  let prevRateBps = -1
  let prevDate = startDate
  let extraIndex = 0

  for (let period = 1; period <= MAX_PERIODS && balance > 0; period += 1) {
    const date = paymentDate(startDate, term.payment_day ?? 0, period)
    const rateBps = rateAt(rates, date)
    const rate = monthlyRate(rateBps)
    const remainingMonths = Math.max(1, term.term_months - (period - 1))
    const interest = bankersRound(balance * rate)

    let principalPortion = 0
    if (term.amortization === 'linear') {
      principalPortion = linearPrincipal
    } else {
      if (rateBps !== prevRateBps) {
        payment = annuityPayment(balance, rate, remainingMonths)
      }
      principalPortion = payment - interest
    }
    if (principalPortion < 0) {
      principalPortion = 0
    }

    let extra = 0
    while (extraIndex < extras.length) {
      const candidate = extras[extraIndex]
      if (candidate.date.getTime() > date.getTime()) {
        break
      }
      if (candidate.date.getTime() > prevDate.getTime()) {
        extra += candidate.amount_cents
      }
      extraIndex += 1
    }

    if (principalPortion + extra >= balance) {
      principalPortion = balance - extra
      if (principalPortion < 0) {
        extra = balance
        principalPortion = 0
      }
    }

    balance -= principalPortion + extra
    if (balance < 0) {
      balance = 0
    }

    rows.push({
      period,
      date: formatDate(date),
      payment_cents: principalPortion + interest,
      principal_cents: principalPortion,
      interest_cents: interest,
      extra_cents: extra,
      balance_cents: balance,
      annual_rate_bps: rateBps,
    })

    prevRateBps = rateBps
    prevDate = date
  }

  return rows
}

function summarize(
  term: LoanTermRow,
  rows: ScheduleRow[],
  extras: ExtraPayment[],
  refixes: RefixPeriodRow[],
  asOf: Date,
): LoanSummary {
  if (rows.length === 0) {
    return {
      original_principal_cents: term.principal_cents,
      monthly_payment_cents: 0,
      payoff_date: formatDate(parseDate(term.start_date)),
      total_interest_cents: 0,
      current_outstanding_cents: term.principal_cents,
      current_rate_bps: 0,
      average_rate_bps: 0,
      next_installment_date: formatDate(parseDate(term.start_date)),
      current_refix_end_date: currentRefixEndDate(refixes, asOf),
    }
  }

  let totalInterest = 0
  let rateSum = 0
  for (const row of rows) {
    totalInterest += row.interest_cents
    rateSum += row.annual_rate_bps
  }

  const summary: LoanSummary = {
    original_principal_cents: term.principal_cents,
    monthly_payment_cents: rows[0].payment_cents,
    payoff_date: rows[rows.length - 1].date,
    total_interest_cents: totalInterest,
    current_outstanding_cents: term.principal_cents,
    current_rate_bps: rows[0].annual_rate_bps,
    average_rate_bps: bankersRound(rateSum / rows.length),
    next_installment_date: rows[rows.length - 1].date,
    current_refix_end_date: currentRefixEndDate(refixes, asOf),
  }

  let lastElapsed: Date | null = null
  for (const row of rows) {
    const rowDate = parseDate(row.date)
    if (rowDate.getTime() <= asOf.getTime()) {
      summary.current_outstanding_cents = row.balance_cents
      summary.current_rate_bps = row.annual_rate_bps
      lastElapsed = rowDate
    }
  }
  for (const extra of extras) {
    if (
      (lastElapsed == null || extra.date.getTime() > lastElapsed.getTime()) &&
      extra.date.getTime() <= asOf.getTime()
    ) {
      summary.current_outstanding_cents -= extra.amount_cents
    }
  }
  if (summary.current_outstanding_cents < 0) {
    summary.current_outstanding_cents = 0
  }
  for (const row of rows) {
    const rowDate = parseDate(row.date)
    if (rowDate.getTime() > asOf.getTime()) {
      summary.monthly_payment_cents = row.payment_cents
      summary.current_rate_bps = row.annual_rate_bps
      summary.next_installment_date = row.date
      break
    }
  }

  return summary
}

function buildRefixOverview(
  periods: RatePeriod[],
  rows: ScheduleRow[],
  payments: ActualPayment[],
): RefixOverviewRow[] {
  return periods.map((period) => {
    const row: RefixOverviewRow = {
      from_date: formatDate(period.from),
      to_date: formatDate(period.to ?? period.from),
      annual_rate_bps: period.annual_rate_bps,
      months_in_effect: 0,
      scheduled_payment_cents: 0,
      planned_principal_cents: 0,
      planned_interest_cents: 0,
      remaining_principal_cents: 0,
      principal_paid_bps: 0,
      actual_principal_cents: 0,
      actual_interest_cents: 0,
    }

    for (const item of rows) {
      const date = parseDate(item.date)
      if (date.getTime() < period.from.getTime()) {
        continue
      }
      if (period.to && date.getTime() >= period.to.getTime()) {
        continue
      }
      row.months_in_effect += 1
      if (row.scheduled_payment_cents === 0) {
        row.scheduled_payment_cents = item.payment_cents
      }
      row.planned_principal_cents += item.principal_cents + item.extra_cents
      row.planned_interest_cents += item.interest_cents
      row.remaining_principal_cents = item.balance_cents
    }
    const startPrincipal = row.planned_principal_cents + row.remaining_principal_cents
    if (startPrincipal > 0) {
      row.principal_paid_bps = bankersRound((row.planned_principal_cents * 10000) / startPrincipal)
    }

    for (const payment of payments) {
      if (payment.date.getTime() < period.from.getTime()) {
        continue
      }
      if (period.to && payment.date.getTime() >= period.to.getTime()) {
        continue
      }
      row.actual_principal_cents += payment.principal_cents
      row.actual_interest_cents += payment.interest_cents
    }

    return row
  })
}

function currentRefixEndDate(refixes: RefixPeriodRow[], asOf: Date): string | null {
  const periods = refixes
    .filter((refix) => refix.deleted === 0)
    .sort((left, right) => left.from_date.localeCompare(right.from_date))

  for (const refix of periods) {
    const from = parseDate(refix.from_date)
    const to = parseDate(refix.to_date)
    if (asOf.getTime() >= from.getTime() && asOf.getTime() < to.getTime()) {
      return formatDate(to)
    }
  }
  for (const refix of periods) {
    const from = parseDate(refix.from_date)
    if (from.getTime() > asOf.getTime()) {
      return formatDate(parseDate(refix.to_date))
    }
  }
  return null
}

function rateAt(rates: RatePeriod[], date: Date): number {
  for (const rate of rates) {
    if (date.getTime() >= rate.from.getTime() && (!rate.to || date.getTime() < rate.to.getTime())) {
      return rate.annual_rate_bps
    }
  }
  if (date.getTime() < rates[0].from.getTime()) {
    return rates[0].annual_rate_bps
  }
  return rates[rates.length - 1].annual_rate_bps
}

function paymentDate(start: Date, paymentDay: number, period: number): Date {
  let day = paymentDay
  if (day < 1) {
    day = start.getUTCDate()
  }
  if (day > 28) {
    day = 28
  }

  const year = start.getUTCFullYear()
  const month = start.getUTCMonth()
  const date = new Date(Date.UTC(year, month + period, day))
  return date
}

function monthlyRate(annualRateBps: number): number {
  return annualRateBps / 10000 / 12
}

function annuityPayment(balance: number, rate: number, months: number): number {
  if (rate === 0) {
    return bankersRound(balance / months)
  }
  const factor = 1 - (1 + rate) ** -months
  return bankersRound((balance * rate) / factor)
}

function bankersRound(value: number): number {
  const floor = Math.floor(value)
  const fraction = value - floor
  if (fraction < 0.5) {
    return floor
  }
  if (fraction > 0.5) {
    return Math.ceil(value)
  }
  return floor % 2 === 0 ? floor : floor + 1
}

function parseDate(value: string): Date {
  if (value.length <= 10) {
    return new Date(`${value.slice(0, 10)}T00:00:00Z`)
  }
  return new Date(value)
}

function formatDate(value: Date): string {
  return value.toISOString().slice(0, 10)
}
