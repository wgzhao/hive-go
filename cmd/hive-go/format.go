package main

import (
	"bufio"
	"encoding/base64"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/mattn/go-runewidth"
	hive "github.com/wgzhao/hive-go"
	"golang.org/x/term"
)

type resultWriter interface {
	WriteHeader(columns []hive.Column) error
	WriteRow(row hive.Row) error
	Close() error
}

// displayColumns returns the columns to render in CLI output. Unless
// keepTablePrefix is true, a leading "table." qualifier (from HiveServer2's
// hive.resultset.use.unique.column.names=true) is stripped whenever the
// resulting column name is unique within the result set (case-insensitively).
// Columns whose stripped names collide (for example in a JOIN) retain their
// full server-provided names so headers and JSON keys stay unambiguous.
func displayColumns(columns []hive.Column, keepTablePrefix bool) []hive.Column {
	if keepTablePrefix || len(columns) == 0 {
		return columns
	}
	short := make([]string, len(columns))
	counts := make(map[string]int, len(columns))
	hasPrefix := false
	for i, col := range columns {
		name := stripTablePrefix(col.Name)
		if name != col.Name {
			hasPrefix = true
		}
		short[i] = name
		counts[strings.ToLower(name)]++
	}
	if !hasPrefix {
		return columns
	}
	out := make([]hive.Column, len(columns))
	for i, col := range columns {
		if counts[strings.ToLower(short[i])] == 1 {
			col.Name = short[i]
		}
		out[i] = col
	}
	return out
}

func stripTablePrefix(name string) string {
	dot := strings.LastIndexByte(name, '.')
	if dot <= 0 || dot >= len(name)-1 {
		return name
	}
	return name[dot+1:]
}

func newResultWriter(opts *resolvedOptions, out io.Writer) resultWriter {
	switch opts.format {
	case "vertical":
		return &verticalWriter{
			out:           out,
			opts:          opts,
			nameWidth:     1,
			maxTotalWidth: effectiveMaxWidth(opts, out),
		}
	case "markdown":
		return newMarkdownWriter(opts, out)
	case "csv":
		return &csvResultWriter{csv: csv.NewWriter(out), opts: opts}
	case "tsv":
		return &tsvWriter{out: bufio.NewWriter(out), opts: opts}
	case "dsv":
		delim := opts.delimiterForDSV
		if delim == "" {
			delim = "|"
		}
		return &dsvWriter{out: bufio.NewWriter(out), opts: opts, delimiter: delim}
	case "json":
		return &jsonWriter{out: out, binaryFormat: opts.binaryFormat}
	case "jsonl":
		return &jsonlWriter{out: out, binaryFormat: opts.binaryFormat}
	default:
		return newTableWriter(opts, out)
	}
}

func effectiveMaxWidth(opts *resolvedOptions, out io.Writer) int {
	if opts.maxWidth > 0 {
		return opts.maxWidth
	}
	if !opts.autoWidth {
		return 0
	}
	var f *os.File
	if file, ok := out.(*os.File); ok {
		f = file
	} else if opts.outputFile == "" {
		f = os.Stdout
	}
	if f == nil || !isTerminal(f) {
		return 0
	}
	if width, _, err := term.GetSize(int(f.Fd())); err == nil && width > 0 {
		return width
	}
	return 0
}

type tableWriter struct {
	out           io.Writer
	opts          *resolvedOptions
	columns       []hive.Column
	rows          [][]string
	maxTotalWidth int

	stream  bool
	started bool
	widths  []int
	numeric []bool
}

// tableStreamBuffer is the number of rows buffered before a streaming table
// fixes its column widths. It is deliberately independent of --fetch-size:
// a tiny fetch size should not produce narrow columns.
const tableStreamBuffer = 1000

func newTableWriter(opts *resolvedOptions, out io.Writer) *tableWriter {
	return &tableWriter{
		out:           out,
		opts:          opts,
		maxTotalWidth: effectiveMaxWidth(opts, out),
		stream:        opts.stream,
	}
}

func (w *tableWriter) WriteHeader(columns []hive.Column) error {
	w.columns = columns
	w.numeric = make([]bool, len(columns))
	for i, col := range columns {
		w.numeric[i] = isNumericType(col.TypeID)
	}
	return nil
}

func (w *tableWriter) WriteRow(row hive.Row) error {
	cells := make([]string, len(row))
	for i, value := range row {
		col := hive.Column{}
		if i < len(w.columns) {
			col = w.columns[i]
		}
		cells[i] = escapeText(formatCell(col, value, w.opts))
	}
	if w.stream && w.started {
		return w.writeRow(cells)
	}
	w.rows = append(w.rows, cells)
	if w.stream && len(w.rows) >= tableStreamBuffer {
		return w.start()
	}
	return nil
}

func (w *tableWriter) start() error {
	if w.started {
		return nil
	}
	w.widths = w.measure()
	var b strings.Builder
	writeBorder(&b, w.widths)
	if !w.opts.noHeader {
		writeTableRow(&b, headerCells(w.columns), w.widths, nil)
		writeBorder(&b, w.widths)
	}
	for _, row := range w.rows {
		writeTableRow(&b, row, w.widths, w.numeric)
	}
	if _, err := io.WriteString(w.out, b.String()); err != nil {
		return err
	}
	w.rows = nil
	w.started = true
	return nil
}

func (w *tableWriter) measure() []int {
	return measureColumnWidths(w.columns, w.rows, escapeText, 0, w.opts.maxColumnWidth, w.maxTotalWidth)
}

func measureColumnWidths(columns []hive.Column, rows [][]string, escape func(string) string, minWidth, maxColWidth, maxTotalWidth int) []int {
	widths := make([]int, len(columns))
	for i, col := range columns {
		width := minWidth
		if n := displayWidth(escape(col.Name)); n > width {
			width = n
		}
		widths[i] = width
	}
	for _, row := range rows {
		for i, cell := range row {
			if i < len(widths) {
				if n := displayWidth(cell); n > widths[i] {
					widths[i] = n
				}
			}
		}
	}
	if maxColWidth > 0 {
		for i, width := range widths {
			if width > maxColWidth {
				widths[i] = maxColWidth
			}
		}
	}
	if maxTotalWidth > 0 {
		fitColumnWidths(widths, maxTotalWidth)
	}
	return widths
}

// fitColumnWidths shrinks column widths so the rendered table (including
// borders and single-space cell padding: 1 + 3*len(widths) + sum(widths))
// fits within maxTotal display cells. Narrow columns stay intact while wider
// columns are capped fairly.
func fitColumnWidths(widths []int, maxTotal int) {
	if len(widths) == 0 || maxTotal <= 0 {
		return
	}
	overhead := 1 + 3*len(widths)
	total := overhead
	for _, w := range widths {
		total += w
	}
	if total <= maxTotal {
		return
	}
	budget := maxTotal - overhead
	if budget <= len(widths) {
		for i := range widths {
			widths[i] = 1
		}
		return
	}

	orig := append([]int(nil), widths...)
	lo, hi := 1, 0
	for _, w := range orig {
		if w > hi {
			hi = w
		}
	}
	for lo < hi {
		mid := lo + (hi-lo+1)/2
		sum := 0
		for _, w := range orig {
			if w > mid {
				sum += mid
			} else {
				sum += w
			}
		}
		if sum <= budget {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	capWidth := lo

	used := 0
	for i, w := range orig {
		if w > capWidth {
			widths[i] = capWidth
		}
		used += widths[i]
	}
	rem := budget - used
	for i := range widths {
		if rem <= 0 {
			break
		}
		if orig[i] > widths[i] {
			widths[i]++
			rem--
		}
	}
}

func (w *tableWriter) writeRow(cells []string) error {
	if w.needsWiden(cells) {
		if err := w.reblock(cells); err != nil {
			return err
		}
	}
	var b strings.Builder
	writeTableRow(&b, cells, w.widths, w.numeric)
	_, err := io.WriteString(w.out, b.String())
	return err
}

func (w *tableWriter) needsWiden(cells []string) bool {
	if w.opts.maxColumnWidth > 0 || w.maxTotalWidth > 0 {
		// Widths are capped on purpose; wider cells are truncated.
		return false
	}
	for i, cell := range cells {
		if i < len(w.widths) && displayWidth(cell) > w.widths[i] {
			return true
		}
	}
	return false
}

// reblock closes the current table block and starts a new one with wider
// columns. Streaming output cannot guess the final widths up front, so this
// keeps values intact instead of silently truncating them.
func (w *tableWriter) reblock(cells []string) error {
	var b strings.Builder
	writeBorder(&b, w.widths)
	for i, cell := range cells {
		if i < len(w.widths) {
			if n := displayWidth(cell); n > w.widths[i] {
				w.widths[i] = n
			}
		}
	}
	b.WriteByte('\n')
	writeBorder(&b, w.widths)
	if !w.opts.noHeader {
		writeTableRow(&b, headerCells(w.columns), w.widths, nil)
		writeBorder(&b, w.widths)
	}
	_, err := io.WriteString(w.out, b.String())
	return err
}

func (w *tableWriter) Close() error {
	if len(w.columns) == 0 {
		return nil
	}
	if !w.started {
		if err := w.start(); err != nil {
			return err
		}
	}
	var b strings.Builder
	writeBorder(&b, w.widths)
	_, err := io.WriteString(w.out, b.String())
	return err
}

func headerCells(columns []hive.Column) []string {
	cells := make([]string, len(columns))
	for i, col := range columns {
		cells[i] = escapeText(col.Name)
	}
	return cells
}

func writeBorder(b *strings.Builder, widths []int) {
	b.WriteByte('+')
	for _, width := range widths {
		b.WriteString(strings.Repeat("-", width+2))
		b.WriteByte('+')
	}
	b.WriteByte('\n')
}

func writeTableRow(b *strings.Builder, cells []string, widths []int, numeric []bool) {
	b.WriteByte('|')
	for i, width := range widths {
		cell := ""
		if i < len(cells) {
			cell = cells[i]
		}
		right := numeric != nil && i < len(numeric) && numeric[i]
		b.WriteByte(' ')
		b.WriteString(pad(cell, width, right))
		b.WriteString(" |")
	}
	b.WriteByte('\n')
}

func pad(s string, width int, right bool) string {
	return padCell(s, width, right, true)
}

func padCell(s string, width int, right, truncate bool) string {
	if truncate && displayWidth(s) > width {
		s = truncateDisplay(s, width)
	}
	n := displayWidth(s)
	if n >= width {
		return s
	}
	spaces := strings.Repeat(" ", width-n)
	if right {
		return spaces + s
	}
	return s + spaces
}

type markdownWriter struct {
	out           io.Writer
	opts          *resolvedOptions
	columns       []hive.Column
	rows          [][]string
	maxTotalWidth int

	stream  bool
	started bool
	widths  []int
	numeric []bool
}

func newMarkdownWriter(opts *resolvedOptions, out io.Writer) *markdownWriter {
	return &markdownWriter{
		out:           out,
		opts:          opts,
		maxTotalWidth: effectiveMaxWidth(opts, out),
		stream:        opts.stream,
	}
}

func (w *markdownWriter) WriteHeader(columns []hive.Column) error {
	w.columns = columns
	w.numeric = make([]bool, len(columns))
	for i, col := range columns {
		w.numeric[i] = isNumericType(col.TypeID)
	}
	return nil
}

func (w *markdownWriter) WriteRow(row hive.Row) error {
	cells := make([]string, len(row))
	for i, value := range row {
		col := hive.Column{}
		if i < len(w.columns) {
			col = w.columns[i]
		}
		cells[i] = escapeMarkdown(formatCell(col, value, w.opts))
	}
	if w.stream && w.started {
		return w.writeRow(cells)
	}
	w.rows = append(w.rows, cells)
	if w.stream && len(w.rows) >= tableStreamBuffer {
		return w.start()
	}
	return nil
}

func (w *markdownWriter) start() error {
	if w.started {
		return nil
	}
	w.widths = w.measure()
	var b strings.Builder
	if !w.opts.noHeader {
		writeMarkdownRow(&b, markdownHeaderCells(w.columns), w.widths, nil, true)
		writeMarkdownSeparator(&b, w.widths, w.numeric)
	}
	for _, row := range w.rows {
		writeMarkdownRow(&b, row, w.widths, w.numeric, true)
	}
	if b.Len() > 0 {
		if _, err := io.WriteString(w.out, b.String()); err != nil {
			return err
		}
	}
	w.rows = nil
	w.started = true
	return nil
}

func (w *markdownWriter) measure() []int {
	return measureColumnWidths(w.columns, w.rows, escapeMarkdown, 3, w.opts.maxColumnWidth, w.maxTotalWidth)
}

func (w *markdownWriter) writeRow(cells []string) error {
	truncate := w.opts.maxColumnWidth > 0 || w.maxTotalWidth > 0
	var b strings.Builder
	writeMarkdownRow(&b, cells, w.widths, w.numeric, truncate)
	_, err := io.WriteString(w.out, b.String())
	return err
}

func (w *markdownWriter) Close() error {
	if len(w.columns) == 0 {
		return nil
	}
	if !w.started {
		return w.start()
	}
	return nil
}

func markdownHeaderCells(columns []hive.Column) []string {
	cells := make([]string, len(columns))
	for i, col := range columns {
		cells[i] = escapeMarkdown(col.Name)
	}
	return cells
}

func writeMarkdownSeparator(b *strings.Builder, widths []int, numeric []bool) {
	b.WriteByte('|')
	for i, width := range widths {
		b.WriteByte(' ')
		right := numeric != nil && i < len(numeric) && numeric[i]
		switch {
		case width <= 1:
			b.WriteByte('-')
		case right:
			b.WriteString(strings.Repeat("-", width-1))
			b.WriteByte(':')
		default:
			b.WriteString(strings.Repeat("-", width))
		}
		b.WriteString(" |")
	}
	b.WriteByte('\n')
}

func writeMarkdownRow(b *strings.Builder, cells []string, widths []int, numeric []bool, truncate bool) {
	b.WriteByte('|')
	for i, width := range widths {
		cell := ""
		if i < len(cells) {
			cell = cells[i]
		}
		right := numeric != nil && i < len(numeric) && numeric[i]
		b.WriteByte(' ')
		b.WriteString(padCell(cell, width, right, truncate))
		b.WriteString(" |")
	}
	b.WriteByte('\n')
}

// widthCondition fixes ambiguous characters at width 1. The package-level
// runewidth helpers read the process locale, which would make table output
// differ between machines; column layout must be reproducible.
var widthCondition = runewidth.Condition{EastAsianWidth: false}

func displayWidth(s string) int {
	return widthCondition.StringWidth(s)
}

// truncateDisplay cuts s to at most width terminal cells, appending an
// ellipsis when anything was removed.
func truncateDisplay(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if displayWidth(s) <= width {
		return s
	}
	var b strings.Builder
	used := 0
	for _, r := range s {
		w := widthCondition.RuneWidth(r)
		if used+w > width-1 {
			break
		}
		b.WriteRune(r)
		used += w
	}
	b.WriteString("…")
	return b.String()
}

type verticalWriter struct {
	out           io.Writer
	opts          *resolvedOptions
	nameWidth     int
	maxTotalWidth int
	row           int
	columns       []hive.Column
}

func (w *verticalWriter) WriteHeader(columns []hive.Column) error {
	w.columns = columns
	for _, col := range columns {
		if n := displayWidth(escapeText(col.Name)); n > w.nameWidth {
			w.nameWidth = n
		}
	}
	return nil
}

func (w *verticalWriter) WriteRow(row hive.Row) error {
	w.row++
	if _, err := fmt.Fprintf(w.out, "*************************** %d. row ***************************\n", w.row); err != nil {
		return err
	}
	for i, value := range row {
		name := strconv.Itoa(i + 1)
		col := hive.Column{}
		if i < len(w.columns) {
			name = escapeText(w.columns[i].Name)
			col = w.columns[i]
		}
		text := escapeText(formatCell(col, value, w.opts))
		nameWidth := w.nameWidth
		cellCap := w.opts.maxColumnWidth
		if w.maxTotalWidth > 0 {
			if nameWidth+3 > w.maxTotalWidth {
				nameWidth = max(1, (w.maxTotalWidth-2)/2)
			}
			avail := max(1, w.maxTotalWidth-nameWidth-2)
			if cellCap == 0 || avail < cellCap {
				cellCap = avail
			}
			if displayWidth(name) > nameWidth {
				name = truncateDisplay(name, nameWidth)
			}
		}
		if cellCap > 0 {
			text = truncateDisplay(text, cellCap)
		}
		padding := strings.Repeat(" ", max(0, nameWidth-displayWidth(name)))
		if _, err := fmt.Fprintf(w.out, "%s%s: %s\n", padding, name, text); err != nil {
			return err
		}
	}
	return nil
}

func (w *verticalWriter) Close() error { return nil }

type csvResultWriter struct {
	csv     *csv.Writer
	opts    *resolvedOptions
	columns []hive.Column
}

func (w *csvResultWriter) WriteHeader(columns []hive.Column) error {
	w.columns = columns
	if w.opts.noHeader {
		return nil
	}
	header := make([]string, len(columns))
	for i, col := range columns {
		header[i] = col.Name
	}
	return w.csv.Write(header)
}

func (w *csvResultWriter) WriteRow(row hive.Row) error {
	record := make([]string, len(row))
	for i, value := range row {
		col := hive.Column{}
		if i < len(w.columns) {
			col = w.columns[i]
		}
		record[i] = formatCell(col, value, w.opts)
	}
	return w.csv.Write(record)
}

func (w *csvResultWriter) Close() error {
	w.csv.Flush()
	return w.csv.Error()
}

type tsvWriter struct {
	out     *bufio.Writer
	opts    *resolvedOptions
	columns []hive.Column
}

func (w *tsvWriter) WriteHeader(columns []hive.Column) error {
	w.columns = columns
	if w.opts.noHeader {
		return nil
	}
	cells := make([]string, len(columns))
	for i, col := range columns {
		cells[i] = escapeText(col.Name)
	}
	_, err := w.out.WriteString(strings.Join(cells, "\t") + "\n")
	return err
}

func (w *tsvWriter) WriteRow(row hive.Row) error {
	cells := make([]string, len(row))
	for i, value := range row {
		col := hive.Column{}
		if i < len(w.columns) {
			col = w.columns[i]
		}
		cells[i] = escapeText(formatCell(col, value, w.opts))
	}
	_, err := w.out.WriteString(strings.Join(cells, "\t") + "\n")
	return err
}

func (w *tsvWriter) Close() error { return w.out.Flush() }

type dsvWriter struct {
	out       *bufio.Writer
	opts      *resolvedOptions
	delimiter string
	columns   []hive.Column
}

func (w *dsvWriter) WriteHeader(columns []hive.Column) error {
	w.columns = columns
	if w.opts.noHeader {
		return nil
	}
	cells := make([]string, len(columns))
	for i, col := range columns {
		cells[i] = quoteDSVField(col.Name, w.delimiter)
	}
	_, err := w.out.WriteString(strings.Join(cells, w.delimiter) + "\n")
	return err
}

func (w *dsvWriter) WriteRow(row hive.Row) error {
	cells := make([]string, len(row))
	for i, value := range row {
		col := hive.Column{}
		if i < len(w.columns) {
			col = w.columns[i]
		}
		cells[i] = quoteDSVField(formatCell(col, value, w.opts), w.delimiter)
	}
	_, err := w.out.WriteString(strings.Join(cells, w.delimiter) + "\n")
	return err
}

func (w *dsvWriter) Close() error { return w.out.Flush() }

// quoteDSVField quotes fields containing the delimiter, double-quotes, or
// newlines using standard RFC 4180 double-quote escaping.
func quoteDSVField(s, delimiter string) string {
	if !strings.Contains(s, delimiter) && !strings.ContainsAny(s, "\"\r\n") {
		return s
	}
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

type jsonWriter struct {
	out          io.Writer
	binaryFormat string
	columns      []hive.Column
	started      bool
}

func (w *jsonWriter) WriteHeader(columns []hive.Column) error {
	w.columns = columns
	return nil
}

func (w *jsonWriter) WriteRow(row hive.Row) error {
	var b strings.Builder
	if !w.started {
		b.WriteString("[\n")
		w.started = true
	} else {
		b.WriteString(",\n")
	}
	b.WriteString("  ")
	b.WriteString(jsonObject(w.columns, row, w.binaryFormat))
	_, err := io.WriteString(w.out, b.String())
	return err
}

func (w *jsonWriter) Close() error {
	if !w.started {
		_, err := io.WriteString(w.out, "[]\n")
		return err
	}
	_, err := io.WriteString(w.out, "\n]\n")
	return err
}

type jsonlWriter struct {
	out          io.Writer
	binaryFormat string
	columns      []hive.Column
}

func (w *jsonlWriter) WriteHeader(columns []hive.Column) error {
	w.columns = columns
	return nil
}

func (w *jsonlWriter) WriteRow(row hive.Row) error {
	_, err := io.WriteString(w.out, jsonObject(w.columns, row, w.binaryFormat)+"\n")
	return err
}

func (w *jsonlWriter) Close() error { return nil }

func jsonObject(columns []hive.Column, row hive.Row, binaryFormat string) string {
	var b strings.Builder
	b.WriteByte('{')
	for j, col := range columns {
		if j > 0 {
			b.WriteString(", ")
		}
		key, _ := json.Marshal(col.Name)
		b.Write(key)
		b.WriteString(": ")
		if j < len(row) {
			b.WriteString(jsonValue(col, row[j], binaryFormat))
		} else {
			b.WriteString("null")
		}
	}
	b.WriteByte('}')
	return b.String()
}

func jsonValue(col hive.Column, value hive.Value, binaryFormat string) string {
	if value.Null {
		return "null"
	}
	if value.Kind == hive.KindBool {
		if value.Text == "true" || value.Text == "false" {
			return value.Text
		}
	}
	if value.Kind == hive.KindNumber && isJSONNumber(value.Text) {
		return value.Text
	}
	text := value.Text
	if isBinary(col, value) {
		text = formatBinary(text, binaryFormat)
	}
	quoted, _ := json.Marshal(text)
	return string(quoted)
}

func isJSONNumber(s string) bool {
	if s == "" {
		return false
	}
	switch s[0] {
	case '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
	default:
		return false
	}
	if _, err := strconv.ParseFloat(s, 64); err != nil {
		return false
	}
	return json.Valid([]byte(s))
}

func isNumericType(typeID string) bool {
	switch typeID {
	case "TINYINT_TYPE", "SMALLINT_TYPE", "INT_TYPE", "BIGINT_TYPE",
		"FLOAT_TYPE", "DOUBLE_TYPE", "DECIMAL_TYPE":
		return true
	}
	return false
}

func formatCell(col hive.Column, value hive.Value, opts *resolvedOptions) string {
	if value.Null {
		return opts.nullString
	}
	if isBinary(col, value) {
		return formatBinary(value.Text, opts.binaryFormat)
	}
	return value.Text
}

func isBinary(col hive.Column, value hive.Value) bool {
	return value.Kind == hive.KindBinary || col.TypeID == "BINARY_TYPE"
}

func formatBinary(text, format string) string {
	switch format {
	case "hex":
		return hex.EncodeToString([]byte(text))
	case "text":
		return text
	default:
		return base64.StdEncoding.EncodeToString([]byte(text))
	}
}

func escapeMarkdown(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '|':
			b.WriteString(`\|`)
		case '\r':
			if i+size < len(s) && s[i+size] == '\n' {
				i += size
				_, size = utf8.DecodeRuneInString(s[i:])
			}
			b.WriteString("<br>")
		case '\n':
			b.WriteString("<br>")
		case '\t':
			b.WriteByte(' ')
		default:
			if r < 0x20 {
				fmt.Fprintf(&b, `\x%02x`, r)
			} else {
				b.WriteRune(r)
			}
		}
		i += size
	}
	return b.String()
}

func escapeText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 {
				fmt.Fprintf(&b, `\x%02x`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	return b.String()
}
