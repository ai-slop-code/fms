package tximport

import (
	"context"
	"fmt"
	"io"
	"strings"
)

type slspCurrentParser struct{}

func (slspCurrentParser) FormatKey() string { return "slsp.current.csv.v1" }

func (slspCurrentParser) Detect(_ string, _ []byte, textSample []byte) (DetectorResult, bool) {
	kind, ok := detectSLSPKind(string(textSample))
	if !ok || (kind != "current" && kind != "ambiguous") {
		return DetectorResult{}, false
	}
	confidence := "high"
	if kind == "ambiguous" {
		confidence = "medium"
	}
	return DetectorResult{
		Status:      "matched",
		FormatKey:   "slsp.current.csv.v1",
		BankCode:    "slsp",
		ProductKind: "current",
		Confidence:  confidence,
		Reasons:     []string{"utf16le-semicolon-csv", "recognized-slsp-header-set", "current-account-shape"},
	}, true
}

func (slspCurrentParser) Parse(_ context.Context, file io.Reader) (ParsedFile, error) {
	return parseSLSP(file, "current")
}

type slspCardParser struct{}

func (slspCardParser) FormatKey() string { return "slsp.credit_card.csv.v1" }

func (slspCardParser) Detect(_ string, _ []byte, textSample []byte) (DetectorResult, bool) {
	kind, ok := detectSLSPKind(string(textSample))
	if !ok || (kind != "credit_card" && kind != "ambiguous") {
		return DetectorResult{}, false
	}
	confidence := "high"
	if kind == "ambiguous" {
		confidence = "medium"
	}
	return DetectorResult{
		Status:      "matched",
		FormatKey:   "slsp.credit_card.csv.v1",
		BankCode:    "slsp",
		ProductKind: "credit_card",
		Confidence:  confidence,
		Reasons:     []string{"utf16le-semicolon-csv", "recognized-slsp-header-set", "credit-card-shape"},
	}, true
}

func (slspCardParser) Parse(_ context.Context, file io.Reader) (ParsedFile, error) {
	return parseSLSP(file, "credit_card")
}

func detectSLSPKind(text string) (string, bool) {
	records, err := parseCSVText(normalizeText([]byte(text)), ';')
	if err != nil || len(records) < 2 {
		return "", false
	}
	header := records[0]
	if headerIndex(header, "Dátum splatnosti") < 0 || headerIndex(header, "Suma") < 0 || headerIndex(header, "Mena") < 0 || headerIndex(header, "Partner") < 0 {
		return "", false
	}
	idxCard := headerIndex(header, "Číslo karty")
	idxOwnIBAN := headerIndex(header, "Vlastný IBAN")
	cardSignals := 0
	currentSignals := 0
	for _, record := range records[1:minInt(len(records), 8)] {
		if cell(record, idxCard) != "" {
			cardSignals++
		}
		if cell(record, idxOwnIBAN) != "" {
			currentSignals++
		}
	}
	switch {
	case cardSignals > 0 && currentSignals == 0:
		return "credit_card", true
	case currentSignals > 0 && cardSignals == 0:
		return "current", true
	case cardSignals > currentSignals:
		return "credit_card", true
	case currentSignals > cardSignals:
		return "current", true
	default:
		return "ambiguous", true
	}
}

func parseSLSP(file io.Reader, kind string) (ParsedFile, error) {
	raw, err := io.ReadAll(file)
	if err != nil {
		return ParsedFile{}, err
	}
	records, err := parseCSVText(normalizeText(raw), ';')
	if err != nil {
		return ParsedFile{}, err
	}
	if len(records) < 2 {
		return ParsedFile{}, fmt.Errorf("slsp csv is missing data rows")
	}
	header := records[0]
	idxBooked := headerIndex(header, "Dátum splatnosti")
	idxAmount := headerIndex(header, "Suma")
	idxCurrency := headerIndex(header, "Mena")
	idxPartner := headerIndex(header, "Partner")
	idxPartnerIBAN := headerIndex(header, "IBAN partnera")
	idxPartnerAccount := headerIndex(header, "Číslo účtu partnera")
	idxDescription := headerIndex(header, "Popis transakcie")
	idxReference := headerIndex(header, "Referenčné číslo")
	idxNote := headerIndex(header, "Poznámka")
	idxValueDate := headerIndex(header, "Dátum valuty")
	idxCategory := headerIndex(header, "Kategória")
	idxCardNumber := headerIndex(header, "Číslo karty")
	idxPlace := headerIndex(header, "Miesto použitia karty")
	idxType := headerIndex(header, "Typ transakcie")
	idxConst := headerIndex(header, "Konštantný symbol")
	idxSpec := headerIndex(header, "Špecifický symbol")
	idxVar := headerIndex(header, "Variabilný symbol")
	idxPayerRef := headerIndex(header, "Referencia platiteľa")
	idxRecipientNote := headerIndex(header, "Poznámka pre príjemcu")
	idxMandate := headerIndex(header, "Referencia mandátu")
	idxCID := headerIndex(header, "CID inkasanta")
	if idxBooked < 0 || idxAmount < 0 || idxCurrency < 0 || idxPartner < 0 {
		return ParsedFile{}, fmt.Errorf("slsp csv header is missing required columns")
	}
	rows := make([]NormalizedRow, 0, len(records)-1)
	for i, record := range records[1:] {
		bookedAt, err := parseDotDateUTC(cell(record, idxBooked))
		if err != nil {
			return ParsedFile{}, fmt.Errorf("slsp row %d booked_at: %w", i+2, err)
		}
		valueDateRaw := cell(record, idxValueDate)
		var valueDate *string
		if valueDateRaw != "" {
			parsed, err := parseDotDateUTC(valueDateRaw)
			if err != nil {
				return ParsedFile{}, fmt.Errorf("slsp row %d value_date: %w", i+2, err)
			}
			valueDate = stringPtr(parsed)
		}
		signedAmount, err := parseRequiredSignedCents(cell(record, idxAmount))
		if err != nil {
			return ParsedFile{}, fmt.Errorf("slsp row %d amount: %w", i+2, err)
		}
		description := firstNonEmpty(cell(record, idxDescription), cell(record, idxRecipientNote), cell(record, idxNote), cell(record, idxPlace))
		counterparty := stringPtr(cell(record, idxPartner))
		if kind == "credit_card" && counterparty == nil {
			counterparty = stringPtr(cell(record, idxPlace))
		}
		externalRef := firstNonEmpty(
			cell(record, idxReference),
			cell(record, idxPayerRef),
			cell(record, idxVar),
			cell(record, idxSpec),
			cell(record, idxConst),
			cell(record, idxMandate),
			cell(record, idxCID),
			cell(record, idxCardNumber),
		)
		row := NormalizedRow{
			RowIndex:         i + 1,
			BookedAt:         bookedAt,
			ValueDate:        valueDate,
			Direction:        directionOfSigned(signedAmount),
			AmountCents:      abs64(signedAmount),
			Currency:         strings.ToUpper(cell(record, idxCurrency)),
			Status:           "posted",
			Counterparty:     counterparty,
			CounterpartyIBAN: firstNonEmpty(cell(record, idxPartnerIBAN), cell(record, idxPartnerAccount)),
			Description:      description,
			FeeCents:         0,
			BankCategory:     stringPtr(cell(record, idxCategory)),
			BankTxType:       stringPtr(cell(record, idxType)),
			ExternalRef:      externalRef,
			DedupStrength:    "none",
		}
		row.SourceFingerprint = computeFingerprint(detectorFormatForKind(kind), row)
		rows = append(rows, row)
	}
	return ParsedFile{
		Detector: DetectorResult{Status: "matched", FormatKey: detectorFormatForKind(kind), BankCode: "slsp", ProductKind: kind, Confidence: "high", Reasons: []string{"utf16le-semicolon-csv", "recognized-slsp-header-set"}},
		Rows:     rows,
		Warnings: []string{"statement format does not include a running balance column"},
	}, nil
}

func detectorFormatForKind(kind string) string {
	if kind == "credit_card" {
		return "slsp.credit_card.csv.v1"
	}
	return "slsp.current.csv.v1"
}
