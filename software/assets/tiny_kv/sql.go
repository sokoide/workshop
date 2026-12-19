package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// SQLResult separates the physical plan from work actually performed.
// RowsRead counts logical base rows, not bytes, B+ tree nodes, or disk reads.
type SQLResult struct {
	Columns          []string
	Rows             [][]int64
	Plan             string
	RowsRead         int
	IndexEntriesRead int
	Message          string
}

var sqlSchema = map[string][]string{
	"accounts":  {"id", "balance"},
	"transfers": {"id", "from_id", "to_id", "amount"},
}

// The lexer intentionally recognizes only ASCII names, decimal integers and
// the punctuation in the workshop grammar. Unknown input is never skipped.
func sqlTokens(input string) ([]string, error) {
	var tokens []string
	letter := func(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' }
	digit := func(c byte) bool { return c >= '0' && c <= '9' }
	for i := 0; i < len(input); {
		c, start := input[i], i
		i++
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			continue
		case letter(c):
			for i < len(input) && (letter(input[i]) || digit(input[i])) {
				i++
			}
		case digit(c) || (c == '-' && i < len(input) && digit(input[i])):
			for i < len(input) && digit(input[i]) {
				i++
			}
		case strings.ContainsRune("*,=();", rune(c)):
		default:
			return nil, fmt.Errorf("unsupported SQL character at byte %d: %q", start, c)
		}
		tokens = append(tokens, strings.ToLower(input[start:i]))
	}
	return tokens, nil
}

type sqlParser struct{ tokens []string }

func (p *sqlParser) take() string {
	if len(p.tokens) == 0 {
		return ""
	}
	t := p.tokens[0]
	p.tokens = p.tokens[1:]
	return t
}

func (p *sqlParser) accept(t string) bool {
	if len(p.tokens) == 0 || p.tokens[0] != t {
		return false
	}
	p.take()
	return true
}

func (p *sqlParser) need(tokens ...string) error {
	for _, t := range tokens {
		if got := p.take(); got != t {
			return fmt.Errorf("expected %q, got %q", t, got)
		}
	}
	return nil
}

func (p *sqlParser) integer() (int64, error) {
	t := p.take()
	v, e := strconv.ParseInt(t, 10, 64)
	if e != nil {
		return 0, fmt.Errorf("expected signed 64-bit decimal integer, got %q", t)
	}
	return v, nil
}

func (p *sqlParser) end() error {
	p.accept(";")
	if len(p.tokens) != 0 {
		return fmt.Errorf("unexpected trailing token: %q", p.tokens[0])
	}
	return nil
}

type selectQuery struct {
	table, predicate string
	value            *int64
	columns          []string
	offsets          []int // projection positions in the table's declared schema
}

func (p *sqlParser) parseSelect() (q selectQuery, err error) {
	star := p.accept("*")
	if !star {
		for {
			q.columns = append(q.columns, p.take())
			if !p.accept(",") {
				break
			}
		}
	}
	if err = p.need("from"); err != nil {
		return q, err
	}
	q.table = p.take()
	schema, ok := sqlSchema[q.table]
	if !ok {
		return q, fmt.Errorf("unknown table: %q", q.table)
	}
	if star {
		q.columns = slices.Clone(schema)
	}
	for _, c := range q.columns {
		i := slices.Index(schema, c)
		if i < 0 {
			return q, fmt.Errorf("unknown column %q in %s", c, q.table)
		}
		q.offsets = append(q.offsets, i)
	}
	if p.accept("where") {
		q.predicate = p.take()
		if q.predicate != "id" && !(q.table == "transfers" && q.predicate == "from_id") {
			return q, fmt.Errorf("unsupported predicate column %q in %s", q.predicate, q.table)
		}
		if err = p.need("="); err != nil {
			return q, err
		}
		v, err := p.integer()
		if err != nil {
			return q, err
		}
		q.value = &v
	}
	return q, p.end()
}

func (q selectQuery) explain(db *DB) (plan string, err error) {
	err = db.View(func(tx *Tx) error {
		switch {
		case q.table == "accounts":
			plan = accountPlan(q.value)
		case q.predicate == "id":
			plan = transferPKPlan
		default:
			plan = transferPlan(tx, q.value)
		}
		return nil
	})
	return
}

func (q selectQuery) execute(db *DB) (SQLResult, error) {
	r := SQLResult{Columns: q.columns}
	// Apply the projection only after the access path has selected rows.
	project := func(values ...int64) {
		row := make([]int64, len(q.offsets))
		for i, k := range q.offsets {
			row[i] = values[k]
		}
		r.Rows = append(r.Rows, row)
	}
	var stats QueryStats
	var err error
	if q.table == "accounts" {
		var rows []AccountRow
		rows, stats, err = db.QueryAccounts(q.value)
		for _, row := range rows {
			project(row.ID, row.Balance)
		}
	} else {
		var rows []TransferRow
		if q.predicate == "id" {
			rows, stats, err = db.QueryTransferByID(*q.value)
		} else {
			rows, stats, err = db.QueryTransfers(q.value)
		}
		for _, row := range rows {
			project(row.ID, row.FromID, row.ToID, row.Amount)
		}
	}
	if err != nil {
		return SQLResult{}, err
	}
	r.Plan, r.RowsRead, r.IndexEntriesRead = stats.Plan, stats.RowsRead, stats.IndexEntriesRead
	return r, nil
}

// ExecuteSQL consumes exactly one statement before allowing any mutation.
// Schemas are fixed. Transfers must use DB.Transfer so the ledger cannot be
// inserted independently of its matching debit and credit.
func ExecuteSQL(db *DB, input string) (SQLResult, error) {
	var r SQLResult
	tokens, err := sqlTokens(input)
	if err != nil {
		return r, err
	}
	p := sqlParser{tokens: tokens}
	explain := p.accept("explain")
	if explain || p.accept("select") {
		if explain {
			if err := p.need("select"); err != nil {
				return r, err
			}
		}
		q, err := p.parseSelect()
		if err != nil {
			return r, err
		}
		if explain {
			r.Plan, err = q.explain(db)
			return r, err
		}
		return q.execute(db)
	}
	switch p.take() {
	case "insert":
		if err := p.need("into", "accounts"); err != nil {
			return r, err
		}
		if p.accept("(") {
			if err := p.need("id", ",", "balance", ")"); err != nil {
				return r, err
			}
		}
		if err := p.need("values", "("); err != nil {
			return r, err
		}
		id, err := p.integer()
		if err != nil {
			return r, err
		}
		if err := p.need(","); err != nil {
			return r, err
		}
		balance, err := p.integer()
		if err != nil {
			return r, err
		}
		if err := p.need(")"); err != nil {
			return r, err
		}
		if err := p.end(); err != nil {
			return r, err
		}
		if err := db.CreateAccount(id, balance); err != nil {
			return r, err
		}
		r.Message = "INSERT 1"
	case "create":
		if err := p.need("index", "transfers_from", "on", "transfers", "(", "from_id", ")"); err != nil {
			return r, err
		}
		if err := p.end(); err != nil {
			return r, err
		}
		if err := db.CreateTransferIndex(); err != nil {
			return r, err
		}
		r.Message = "CREATE INDEX"
	default:
		return r, fmt.Errorf("expected SELECT, EXPLAIN SELECT, INSERT INTO accounts, or CREATE INDEX")
	}
	return r, nil
}
