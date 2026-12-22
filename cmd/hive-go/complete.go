package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
	"unicode"
)

var sortedHiveKeywords = func() []string {
	out := make([]string, 0, len(hiveKeywords))
	for k := range hiveKeywords {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}()

var setOptionKeys = []string{
	"binaryformat",
	"delimiter",
	"delimiterfordsv",
	"fetchsize",
	"header",
	"logs",
	"maxwidth",
	"nullstring",
	"outputformat",
	"progress",
	"tableprefix",
	"timing",
	"verbose",
}

var outputFormatNames = []string{
	"csv",
	"dsv",
	"json",
	"jsonl",
	"markdown",
	"md",
	"table",
	"tsv",
	"vertical",
}

var binaryFormatNames = []string{"base64", "hex", "text"}
var onOffNames = []string{"off", "on"}

// sqlCompleter implements readline.AutoCompleter for the interactive REPL.
// It completes SQL keywords, ! meta commands, !set keys/values, connection
// aliases, and lazily cached database/table names.
type sqlCompleter struct {
	state   *replState
	pending func() string

	dbsLoaded    bool
	tablesLoaded bool
	tablesDB     string
	databases    []string
	tables       []string
	dbTables     map[string][]string
}

func newSQLCompleter(state *replState) *sqlCompleter {
	return &sqlCompleter{
		state:    state,
		dbTables: map[string][]string{},
	}
}

func (c *sqlCompleter) invalidate() {
	if c == nil {
		return
	}
	c.dbsLoaded = false
	c.tablesLoaded = false
	c.tablesDB = ""
	c.databases = nil
	c.tables = nil
	c.dbTables = map[string][]string{}
}

func (c *sqlCompleter) onUseDB(db string) {
	if c == nil {
		return
	}
	if !strings.EqualFold(c.tablesDB, db) {
		c.tablesLoaded = false
		c.tables = nil
		c.tablesDB = db
	}
}

func (c *sqlCompleter) rehash(ctx context.Context) (int, int, error) {
	c.invalidate()
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	dbs, err := c.fetchSingleColumn(reqCtx, "SHOW DATABASES")
	if err != nil {
		return 0, 0, err
	}
	tables, err := c.fetchSingleColumn(reqCtx, "SHOW TABLES")
	if err != nil {
		return 0, 0, err
	}
	c.databases = dbs
	c.tables = tables
	c.tablesDB = c.state.currentDB
	c.dbsLoaded = true
	c.tablesLoaded = true
	return len(dbs), len(tables), nil
}

func (c *sqlCompleter) ensureDatabases() {
	if c.dbsLoaded || c.state == nil || c.state.client == nil {
		return
	}
	c.dbsLoaded = true
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if dbs, err := c.fetchSingleColumn(ctx, "SHOW DATABASES"); err == nil {
		c.databases = dbs
	}
}

func (c *sqlCompleter) ensureTables() {
	if c.state == nil || c.state.client == nil {
		return
	}
	if c.tablesLoaded && strings.EqualFold(c.tablesDB, c.state.currentDB) {
		return
	}
	c.tablesLoaded = true
	c.tablesDB = c.state.currentDB
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if tables, err := c.fetchSingleColumn(ctx, "SHOW TABLES"); err == nil {
		c.tables = tables
	}
}

func (c *sqlCompleter) tablesForDB(db string) []string {
	if c.state == nil || c.state.client == nil || db == "" {
		return nil
	}
	if strings.EqualFold(db, c.state.currentDB) {
		c.ensureTables()
		return c.tables
	}
	key := strings.ToLower(db)
	if cached, ok := c.dbTables[key]; ok {
		return cached
	}
	// Only query HiveServer2 if db is a known database to avoid failing RPCs on
	// arbitrary table aliases like "t.col".
	c.ensureDatabases()
	known := false
	for _, d := range c.databases {
		if strings.EqualFold(d, db) {
			known = true
			break
		}
	}
	if !known {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	tables, err := c.fetchSingleColumn(ctx, "SHOW TABLES IN "+quoteTable(db))
	if err != nil {
		c.dbTables[key] = nil
		return nil
	}
	c.dbTables[key] = tables
	return tables
}

// fetchSingleColumn runs a lightweight metadata query (SHOW DATABASES /
// SHOW TABLES) silently without emitting logs, progress, or output.
func (c *sqlCompleter) fetchSingleColumn(ctx context.Context, sql string) ([]string, error) {
	client := c.state.client
	if client == nil {
		return nil, fmt.Errorf("not connected")
	}
	client.SetLogf(nil)
	client.SetOperationLogFunc(nil)
	client.SetProgressFunc(nil)
	defer c.state.applyVerbose()

	res, err := client.Execute(ctx, sql)
	if err != nil {
		return nil, err
	}
	defer res.Close()

	var items []string
	for {
		row, err := res.Next(ctx)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if len(row) > 0 && !row[0].Null && row[0].Text != "" {
			items = append(items, row[0].Text)
		}
	}
	sort.Strings(items)
	return items, nil
}

// Do implements readline.AutoCompleter.
func (c *sqlCompleter) Do(line []rune, pos int) ([][]rune, int) {
	if pos < 0 {
		pos = 0
	}
	if pos > len(line) {
		pos = len(line)
	}
	before := string(line[:pos])
	pendingText := ""
	if c.pending != nil {
		pendingText = c.pending()
	}

	if strings.TrimSpace(pendingText) == "" {
		trimmedLeft := strings.TrimLeft(before, " \t")
		if strings.HasPrefix(trimmedLeft, "!") {
			return c.completeMeta(trimmedLeft)
		}
		if matches, length, ok := c.completeBareHelp(trimmedLeft); ok {
			return matches, length
		}
	}
	return c.completeSQL(pendingText, before)
}

func (c *sqlCompleter) completeBareHelp(input string) ([][]rune, int, bool) {
	if strings.EqualFold(input, "help") {
		return [][]rune{[]rune(" ")}, len([]rune(input)), true
	}
	if len(input) <= 4 || !strings.EqualFold(input[:4], "help") {
		return nil, 0, false
	}
	if input[4] != ' ' && input[4] != '\t' {
		return nil, 0, false
	}
	endsWithSpace := input[len(input)-1] == ' ' || input[len(input)-1] == '\t'
	fields := strings.Fields(input)
	if len(fields) == 0 {
		return nil, 0, false
	}
	var argIndex int
	var prefix string
	if endsWithSpace {
		argIndex = len(fields)
		prefix = ""
	} else {
		argIndex = len(fields) - 1
		prefix = fields[len(fields)-1]
	}
	if argIndex == 1 {
		matches, length := matchCandidates(prefix, helpTopicNames(), false)
		return matches, length, true
	}
	return nil, 0, true
}

func (c *sqlCompleter) completeMeta(input string) ([][]rune, int) {
	// Still typing the command name itself (no whitespace yet).
	if !strings.ContainsAny(input, " \t") {
		return matchCandidates(input, helpMetaCommandNames(), false)
	}

	endsWithSpace := input[len(input)-1] == ' ' || input[len(input)-1] == '\t'
	fields := strings.Fields(input)
	if len(fields) == 0 {
		return nil, 0
	}
	cmd := strings.ToLower(fields[0])

	var argIndex int
	var prefix string
	if endsWithSpace {
		argIndex = len(fields) // 1-based: 1 means first arg after cmd
		prefix = ""
	} else {
		argIndex = len(fields) - 1
		prefix = fields[len(fields)-1]
	}

	switch cmd {
	case "!help", "!h", "!?":
		if argIndex == 1 {
			return matchCandidates(prefix, helpTopicNames(), false)
		}
	case "!set":
		if argIndex == 1 {
			return matchCandidates(prefix, setOptionKeys, false)
		}
		if argIndex == 2 {
			switch strings.ToLower(fields[1]) {
			case "outputformat", "format":
				return matchCandidates(prefix, outputFormatNames, false)
			case "binaryformat", "binary-format":
				return matchCandidates(prefix, binaryFormatNames, false)
			case "verbose", "timing", "logs", "progress", "header",
				"tableprefix", "table-prefix", "showtableprefix", "show-table-prefix":
				return matchCandidates(prefix, onOffNames, false)
			case "maxwidth":
				return matchCandidates(prefix, []string{"0", "auto"}, false)
			}
		}
	case "!outputformat":
		if argIndex == 1 {
			return matchCandidates(prefix, outputFormatNames, false)
		}
	case "!verbose", "!timing", "!logs", "!progress":
		if argIndex == 1 {
			return matchCandidates(prefix, onOffNames, false)
		}
	case "!record", "!script":
		if argIndex == 1 {
			return matchCandidates(prefix, []string{"off"}, false)
		}
	case "!connect":
		if argIndex == 1 && c.state != nil && c.state.opts != nil && c.state.opts.beeline != nil {
			names := c.state.opts.beeline.AliasNames()
			aliases := make([]string, 0, len(names))
			for _, n := range names {
				aliases = append(aliases, "@"+n)
			}
			return matchCandidates(prefix, aliases, false)
		}
	case "!describe", "!columns":
		if argIndex == 1 {
			return c.completeDescribeTarget(prefix, true)
		}
		if argIndex == 2 && (strings.EqualFold(fields[1], "extended") || strings.EqualFold(fields[1], "formatted")) {
			return c.completeDescribeTarget(prefix, false)
		}
	}
	return nil, 0
}

func (c *sqlCompleter) completeDescribeTarget(prefix string, includeModifiers bool) ([][]rune, int) {
	if dot := strings.LastIndexByte(prefix, '.'); dot >= 0 {
		db := prefix[:dot]
		tblPrefix := prefix[dot+1:]
		return matchCandidates(tblPrefix, c.tablesForDB(db), false)
	}
	c.ensureTables()
	c.ensureDatabases()
	var pool []string
	if includeModifiers {
		pool = append(pool, "extended", "formatted")
	}
	pool = append(pool, c.tables...)
	pool = append(pool, c.databases...)
	return matchCandidates(prefix, dedupSorted(pool), false)
}

func (c *sqlCompleter) completeSQL(pendingText, before string) ([][]rune, int) {
	runes := []rune(before)
	wordStart := len(runes)
	for wordStart > 0 && isCompleteWordRune(runes[wordStart-1]) {
		wordStart--
	}
	word := string(runes[wordStart:])

	// Check for qualified db.table completion.
	if wordStart > 0 && runes[wordStart-1] == '.' {
		dbEnd := wordStart - 1
		dbStart := dbEnd
		for dbStart > 0 && isCompleteWordRune(runes[dbStart-1]) {
			dbStart--
		}
		if dbStart < dbEnd {
			db := string(runes[dbStart:dbEnd])
			if tables := c.tablesForDB(db); len(tables) > 0 {
				return matchCandidates(word, tables, false)
			}
		}
		return nil, 0
	}

	prevTok := lastSQLToken(pendingText + string(runes[:wordStart]))

	switch prevTok {
	case "USE", "DATABASE", "SCHEMA":
		c.ensureDatabases()
		var pool []string
		pool = append(pool, c.databases...)
		if word != "" {
			pool = append(pool, caseMatchKeywords(word, sortedHiveKeywords)...)
		}
		return matchCandidates(word, dedupPreserveOrder(pool), false)

	case "FROM", "JOIN", "INTO", "TABLE", "DESCRIBE", "DESC", "TRUNCATE", "EXTENDED", "FORMATTED":
		c.ensureTables()
		c.ensureDatabases()
		var pool []string
		pool = append(pool, c.tables...)
		pool = append(pool, c.databases...)
		if word != "" {
			pool = append(pool, caseMatchKeywords(word, sortedHiveKeywords)...)
		}
		return matchCandidates(word, dedupPreserveOrder(pool), false)
	}

	if word == "" {
		return nil, 0
	}

	c.ensureTables()
	c.ensureDatabases()

	keywords := caseMatchKeywords(word, sortedHiveKeywords)
	pool := make([]string, 0, len(c.tables)+len(c.databases)+len(keywords))
	pool = append(pool, c.tables...)
	pool = append(pool, c.databases...)
	pool = append(pool, keywords...)
	return matchCandidates(word, dedupPreserveOrder(pool), false)
}

func isCompleteWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-'
}

func lastSQLToken(s string) string {
	runes := []rune(s)
	i := len(runes) - 1
	for i >= 0 && unicode.IsSpace(runes[i]) {
		i--
	}
	if i < 0 {
		return ""
	}
	end := i + 1
	for i >= 0 && isCompleteWordRune(runes[i]) {
		i--
	}
	return strings.ToUpper(string(runes[i+1 : end]))
}

func caseMatchKeywords(prefix string, keywords []string) []string {
	lowercase := true
	for _, r := range prefix {
		if unicode.IsUpper(r) {
			lowercase = false
			break
		}
	}
	if !lowercase {
		return keywords
	}
	out := make([]string, len(keywords))
	for i, kw := range keywords {
		out[i] = strings.ToLower(kw)
	}
	return out
}

func matchCandidates(prefix string, candidates []string, caseSensitive bool) ([][]rune, int) {
	prefixRunes := []rune(prefix)
	lowerPrefix := strings.ToLower(prefix)
	var matches [][]rune
	for _, cand := range candidates {
		if caseSensitive {
			if !strings.HasPrefix(cand, prefix) {
				continue
			}
		} else {
			if !strings.HasPrefix(strings.ToLower(cand), lowerPrefix) {
				continue
			}
		}
		candRunes := []rune(cand)
		if len(candRunes) < len(prefixRunes) {
			continue
		}
		matches = append(matches, candRunes[len(prefixRunes):])
	}
	return matches, len(prefixRunes)
}

func dedupSorted(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	out := append([]string(nil), items...)
	sort.Strings(out)
	n := 0
	for _, item := range out {
		if n == 0 || out[n-1] != item {
			out[n] = item
			n++
		}
	}
	return out[:n]
}

func dedupPreserveOrder(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		key := strings.ToLower(item)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, item)
	}
	return out
}
