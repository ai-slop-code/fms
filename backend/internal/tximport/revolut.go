package tximport

import (
	"context"
	"fmt"
	"io"
	"strings"
)

type revolutParser struct{}

func (revolutParser) FormatKey() string { return "revolut.current.csv.v1" }

func (revolutParser) Detect(_ string, _ []byte, textSample []byte) (DetectorResult, bool) {
	text := trimLines(string(textSample))
	if !hasCSVHeader(text, "Type,Product,Started Date,Completed Date,Description,Amount,Fee,Currency,State,Balance") {
		return DetectorResult{}, false
	}
	return DetectorResult{
		Status:      "matched",
		FormatKey:   "revolut.current.csv.v1",
		BankCode:    "revolut",
		ProductKind: "current",
		Confidence:  "high",
		Reasons:     []string{"recognized-revolut-header-set", "utf8-comma-csv", "row-shape-match"},
	}, true
}

func (revolutParser) Parse(_ context.Context, file io.Reader) (ParsedFile, error) {
	raw, err := io.ReadAll(file)
	if err != nil {
		return ParsedFile{}, err
	}
	records, err := parseCSVText(normalizeText(raw), ',')
	if err != nil {
		return ParsedFile{}, err
	}
	if len(records) < 2 {
		return ParsedFile{}, fmt.Errorf("revolut csv is missing data rows")
	}
	header := records[0]
	idxType := headerIndex(header, "Type")
	idxStarted := headerIndex(header, "Started Date")
	idxCompleted := headerIndex(header, "Completed Date")
	idxDescription := headerIndex(header, "Description")
	idxAmount := headerIndex(header, "Amount")
	idxFee := headerIndex(header, "Fee")
	idxCurrency := headerIndex(header, "Currency")
	idxState := headerIndex(header, "State")
	idxBalance := headerIndex(header, "Balance")
	if idxType < 0 || idxStarted < 0 || idxAmount < 0 || idxCurrency < 0 || idxState < 0 {
		return ParsedFile{}, fmt.Errorf("revolut csv header is missing required columns")
	}
	rows := make([]NormalizedRow, 0, len(records)-1)
	for i, record := range records[1:] {
		bookedAt, err := parseISODateTimeUTC(cell(record, idxStarted))
		if err != nil {
			return ParsedFile{}, fmt.Errorf("revolut row %d booked_at: %w", i+2, err)
		}
		valueDateText := cell(record, idxCompleted)
		var valueDate *string
		if valueDateText != "" {
			parsed, err := parseISODateTimeUTC(valueDateText)
			if err != nil {
				return ParsedFile{}, fmt.Errorf("revolut row %d value_date: %w", i+2, err)
			}
			valueDate = stringPtr(parsed)
		}
		signedAmount, err := parseRequiredSignedCents(cell(record, idxAmount))
		if err != nil {
			return ParsedFile{}, fmt.Errorf("revolut row %d amount: %w", i+2, err)
		}
		feeCents, err := parseSignedCents(cell(record, idxFee))
		if err != nil {
			return ParsedFile{}, fmt.Errorf("revolut row %d fee: %w", i+2, err)
		}
		var balance *int64
		if balanceText := cell(record, idxBalance); balanceText != "" {
			balanceCents, err := parseSignedCents(balanceText)
			if err != nil {
				return ParsedFile{}, fmt.Errorf("revolut row %d balance: %w", i+2, err)
			}
			balance = int64Ptr(balanceCents)
		}
		status := map[string]string{
			"COMPLETED": "posted",
			"PENDING":   "pending",
			"REVERTED":  "reverted",
		}[strings.ToUpper(cell(record, idxState))]
		if status == "" {
			status = "posted"
		}
		row := NormalizedRow{
			RowIndex:      i + 1,
			BookedAt:      bookedAt,
			ValueDate:     valueDate,
			Direction:     directionOfSigned(signedAmount),
			AmountCents:   abs64(signedAmount),
			Currency:      strings.ToUpper(cell(record, idxCurrency)),
			Status:        status,
			Description:   stringPtr(cell(record, idxDescription)),
			FeeCents:      abs64(feeCents),
			BalanceCents:  balance,
			BankTxType:    stringPtr(cell(record, idxType)),
			DedupStrength: "none",
		}
		row.SourceFingerprint = computeFingerprint("revolut.current.csv.v1", row)
		rows = append(rows, row)
	}
	return ParsedFile{
		Detector: DetectorResult{Status: "matched", FormatKey: "revolut.current.csv.v1", BankCode: "revolut", ProductKind: "current", Confidence: "high", Reasons: []string{"recognized-revolut-header-set", "utf8-comma-csv", "row-shape-match"}},
		Rows:     rows,
	}, nil
}

func directionOfSigned(value int64) string {
	if value < 0 {
		return "out"
	}
	return "in"
}

func abs64(value int64) int64 {
	if value < 0 {
		return -value
	}
	return value
}
