package tximport

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/extrame/xls"
)

type vubXLSParser struct{}

func (vubXLSParser) FormatKey() string { return "vub.current.xls.v1" }

func (vubXLSParser) Detect(_ string, head []byte, _ []byte) (DetectorResult, bool) {
	if !isOLEHeader(head) {
		return DetectorResult{}, false
	}
	rows, headerRow, err := readVUBCells(head, false)
	if err != nil || headerRow < 0 || len(rows) == 0 {
		return DetectorResult{}, false
	}
	return DetectorResult{
		Status:      "matched",
		FormatKey:   "vub.current.xls.v1",
		BankCode:    "vub",
		ProductKind: "current",
		Confidence:  "high",
		Reasons:     []string{"ole-biff-xls", "recognized-vub-header-set", "transaction-table-match"},
	}, true
}

func (vubXLSParser) Parse(_ context.Context, file io.Reader) (ParsedFile, error) {
	raw, err := io.ReadAll(file)
	if err != nil {
		return ParsedFile{}, err
	}
	rows, headerRow, err := readVUBCells(raw, true)
	if err != nil {
		return ParsedFile{}, err
	}
	if headerRow < 0 {
		return ParsedFile{}, fmt.Errorf("vub xls transaction header not found")
	}
	out := make([]NormalizedRow, 0, len(rows))
	for i := headerRow + 1; i < len(rows); i++ {
		row := rows[i]
		if len(row) < 5 || strings.TrimSpace(row[0]) == "" || strings.EqualFold(strings.TrimSpace(row[0]), "DATE") {
			continue
		}
		bookedAt, err := parseDotDateUTC(strings.TrimSpace(row[0]))
		if err != nil {
			if len(out) > 0 {
				break
			}
			continue
		}
		signedAmount, err := parseRequiredSignedCents(strings.TrimSpace(row[3]))
		if err != nil {
			return ParsedFile{}, fmt.Errorf("vub row %d amount: %w", i+1, err)
		}
		description := stringPtr(strings.TrimSpace(row[2]))
		rowOut := NormalizedRow{
			RowIndex:      len(out) + 1,
			BookedAt:      bookedAt,
			Direction:     directionOfSigned(signedAmount),
			AmountCents:   abs64(signedAmount),
			Currency:      strings.ToUpper(strings.TrimSpace(row[4])),
			Status:        "posted",
			Description:   description,
			FeeCents:      0,
			BankTxType:    stringPtr(strings.TrimSpace(row[1])),
			ExternalRef:   description,
			DedupStrength: "none",
		}
		rowOut.SourceFingerprint = computeFingerprint("vub.current.xls.v1", rowOut)
		out = append(out, rowOut)
	}
	return ParsedFile{
		Detector: DetectorResult{Status: "matched", FormatKey: "vub.current.xls.v1", BankCode: "vub", ProductKind: "current", Confidence: "high", Reasons: []string{"ole-biff-xls", "recognized-vub-header-set", "transaction-table-match"}},
		Rows:     out,
		Warnings: []string{"statement format does not include a running balance column"},
	}, nil
}

func readVUBCells(raw []byte, all bool) ([][]string, int, error) {
	wb, err := xls.OpenReader(bytes.NewReader(raw), "utf-8")
	if err != nil {
		return nil, -1, err
	}
	limit := 40
	if all {
		limit = 5000
	}
	rows := wb.ReadAllCells(limit)
	headerRow := -1
	for i, row := range rows {
		if len(row) < 5 {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(row[0]), "DATE") && strings.EqualFold(strings.TrimSpace(row[1]), "TRANSACTION TYPE") && strings.EqualFold(strings.TrimSpace(row[2]), "DESCRIPTION") && strings.EqualFold(strings.TrimSpace(row[3]), "AMOUNT") && strings.EqualFold(strings.TrimSpace(row[4]), "CURRENCY") {
			headerRow = i
			break
		}
	}
	return rows, headerRow, nil
}
