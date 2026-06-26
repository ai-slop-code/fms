package tximport

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

// DetectorResult is the format-detection outcome for one uploaded file.
type DetectorResult struct {
	Status      string   `json:"status"`
	FormatKey   string   `json:"format_key,omitempty"`
	BankCode    string   `json:"bank_code,omitempty"`
	ProductKind string   `json:"product_kind,omitempty"`
	Confidence  string   `json:"confidence"`
	Reasons     []string `json:"reasons"`
}

// NormalizedRow is the bank-agnostic import shape staged before commit.
type NormalizedRow struct {
	RowIndex          int
	BookedAt          string
	ValueDate         *string
	Direction         string
	AmountCents       int64
	Currency          string
	Status            string
	Counterparty      *string
	CounterpartyIBAN  *string
	Description       *string
	FeeCents          int64
	BalanceCents      *int64
	BankCategory      *string
	BankTxType        *string
	ExternalRef       *string
	SourceFingerprint string
	DedupHash         string
	DedupStrength     string
	ParseWarnings     []string
}

// ParsedFile is a fully parsed import preview candidate.
type ParsedFile struct {
	Detector DetectorResult
	Rows     []NormalizedRow
	Warnings []string
}

// Parser detects and parses one supported statement family.
type Parser interface {
	FormatKey() string
	Detect(name string, head []byte, textSample []byte) (DetectorResult, bool)
	Parse(ctx context.Context, file io.Reader) (ParsedFile, error)
}

func parserCatalog() []Parser {
	return []Parser{
		revolutParser{},
		slspCurrentParser{},
		slspCardParser{},
		vubXLSParser{},
	}
}

func readAllLimited(r io.Reader, max int64) ([]byte, error) {
	if max <= 0 {
		return nil, fmt.Errorf("upload limit must be greater than 0")
	}
	raw, err := io.ReadAll(io.LimitReader(r, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > max {
		return nil, fmt.Errorf("uploaded file exceeds the configured size limit")
	}
	return raw, nil
}

func sha256Hex(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func normalizeText(raw []byte) string {
	if looksUTF16LE(raw) {
		return decodeUTF16LE(raw)
	}
	return string(raw)
}

func looksUTF16LE(raw []byte) bool {
	if len(raw) >= 2 && raw[0] == 0xff && raw[1] == 0xfe {
		return true
	}
	if len(raw) < 8 {
		return false
	}
	zeros := 0
	for i := 1; i < len(raw) && i < 64; i += 2 {
		if raw[i] == 0 {
			zeros++
		}
	}
	return zeros >= 8
}

func decodeUTF16LE(raw []byte) string {
	if len(raw) >= 2 && raw[0] == 0xff && raw[1] == 0xfe {
		raw = raw[2:]
	}
	if len(raw)%2 == 1 {
		raw = raw[:len(raw)-1]
	}
	words := make([]uint16, 0, len(raw)/2)
	for i := 0; i+1 < len(raw); i += 2 {
		words = append(words, uint16(raw[i])|uint16(raw[i+1])<<8)
	}
	return string(utf16.Decode(words))
}

func parseCSVText(text string, comma rune) ([][]string, error) {
	r := csv.NewReader(strings.NewReader(text))
	r.Comma = comma
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	return r.ReadAll()
}

func parseISODateTimeUTC(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	t, err := time.ParseInLocation("2006-01-02 15:04:05", value, time.UTC)
	if err != nil {
		return "", err
	}
	return t.UTC().Format(time.RFC3339), nil
}

func parseDotDateUTC(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	t, err := time.ParseInLocation("02.01.2006", value, time.UTC)
	if err != nil {
		return "", err
	}
	return t.UTC().Format(time.RFC3339), nil
}

func parseSignedCents(value string) (int64, error) {
	clean := strings.TrimSpace(value)
	clean = strings.ReplaceAll(clean, "\u00a0", "")
	clean = strings.ReplaceAll(clean, " ", "")
	if strings.Contains(clean, ",") && strings.Contains(clean, ".") {
		clean = strings.ReplaceAll(clean, ".", "")
	}
	clean = strings.ReplaceAll(clean, ",", ".")
	if clean == "" {
		return 0, nil
	}
	f, err := strconv.ParseFloat(clean, 64)
	if err != nil {
		return 0, err
	}
	return int64(f*100 + float64(signOf(f))*0.5), nil
}

func parseRequiredSignedCents(value string) (int64, error) {
	if strings.TrimSpace(value) == "" {
		return 0, fmt.Errorf("amount is required")
	}
	return parseSignedCents(value)
}

func signOf(v float64) int64 {
	if v < 0 {
		return -1
	}
	return 1
}

func stringPtr(value string) *string {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	copy := value
	return &copy
}

func int64Ptr(value int64) *int64 {
	copy := value
	return &copy
}

func firstNonEmpty(values ...string) *string {
	for _, value := range values {
		if p := stringPtr(value); p != nil {
			return p
		}
	}
	return nil
}

func stableHash(parts ...string) string {
	joined := strings.Join(parts, "|")
	return sha256Hex([]byte(joined))
}

func optionalString(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}

func optionalInt(value *int64) string {
	if value == nil {
		return ""
	}
	return strconv.FormatInt(*value, 10)
}

func computeFingerprint(formatKey string, row NormalizedRow) string {
	return stableHash(
		formatKey,
		row.BookedAt,
		optionalString(row.ValueDate),
		row.Direction,
		strconv.FormatInt(row.AmountCents, 10),
		row.Currency,
		row.Status,
		optionalString(row.Counterparty),
		optionalString(row.CounterpartyIBAN),
		optionalString(row.Description),
		strconv.FormatInt(row.FeeCents, 10),
		optionalInt(row.BalanceCents),
		optionalString(row.BankCategory),
		optionalString(row.BankTxType),
		optionalString(row.ExternalRef),
	)
}

func computeStrongDedup(productUUID string, row NormalizedRow) (string, string) {
	if ext := optionalString(row.ExternalRef); ext != "" {
		return stableHash(productUUID, ext, row.Direction, strconv.FormatInt(row.AmountCents, 10), row.Currency), "strong"
	}
	if iban := optionalString(row.CounterpartyIBAN); iban != "" && optionalString(row.ValueDate) != "" {
		return stableHash(productUUID, iban, optionalString(row.ValueDate), row.Direction, strconv.FormatInt(row.AmountCents, 10), row.Currency), "strong"
	}
	if desc := optionalString(row.Description); strings.Contains(desc, "/ID.") || strings.HasPrefix(desc, "NO.") {
		return stableHash(productUUID, desc, row.BookedAt, row.Direction, strconv.FormatInt(row.AmountCents, 10), row.Currency), "strong"
	}
	return "", "none"
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func headerIndex(header []string, name string) int {
	for i, value := range header {
		if strings.TrimSpace(value) == name {
			return i
		}
	}
	return -1
}

func cell(record []string, idx int) string {
	if idx < 0 || idx >= len(record) {
		return ""
	}
	return strings.TrimSpace(record[idx])
}

func trimLines(text string) string {
	return strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
}

func sampleText(raw []byte) []byte {
	if len(raw) > 8192 {
		raw = raw[:8192]
	}
	return []byte(normalizeText(raw))
}

func hasCSVHeader(text string, prefix string) bool {
	text = trimLines(text)
	return strings.HasPrefix(text, prefix)
}

func readerFromBytes(raw []byte) io.Reader {
	return bytes.NewReader(raw)
}
