package mcpmock

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"modernc.org/sqlite"
)

const (
	SQLRowLimit       = 500
	SQLTimeout        = time.Second
	sqlDriver         = "sqlite"
	sqlMemoryDSN      = "file::memory:?mode=memory"
	MsgOneStatement   = "only one SELECT or WITH statement is allowed"
	MsgQueryTimeout   = "query timeout"
	MsgTruncated      = "truncated: showing the first 500 rows"
	SQLValueLimit     = 256 << 10
	SQLColumnLimit    = 64
	SQLResultLimit    = 1 << 20
	MsgTooLarge       = "truncated: the result passed the 1 MB limit"
	sqliteLimitLength = 0
	sqliteLimitColumn = 2
)

var (
	errOneStatement = errors.New(MsgOneStatement)
	safeColumnType  = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_ (),]*$`)
)

type sqlColumn struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

type sqlTable struct {
	Name    string      `json:"name"`
	Columns []sqlColumn `json:"columns"`
	Rows    [][]any     `json:"rows"`
}

type sqlFixture struct {
	Tables []sqlTable `json:"tables"`
}

func decodeSQL(fixture json.RawMessage) (sqlFixture, error) {
	var doc sqlFixture
	if err := json.Unmarshal(fixture, &doc); err != nil {
		return doc, fmt.Errorf("the data source is unavailable")
	}
	return doc, nil
}

func sqlListTables(_ context.Context, fixture json.RawMessage, _ arguments) (any, error) {
	doc, err := decodeSQL(fixture)
	if err != nil {
		return nil, err
	}
	tables := []object{}
	for _, table := range doc.Tables {
		tables = append(tables, object{"name": table.Name, "rows": len(table.Rows)})
	}
	return object{"tables": tables}, nil
}

func sqlDescribe(_ context.Context, fixture json.RawMessage, args arguments) (any, error) {
	name, err := args.required("table")
	if err != nil {
		return nil, err
	}
	doc, err := decodeSQL(fixture)
	if err != nil {
		return nil, err
	}
	for _, table := range doc.Tables {
		if strings.EqualFold(table.Name, name) {
			return object{"name": table.Name, "columns": table.Columns, "rows": len(table.Rows)}, nil
		}
	}
	return nil, fmt.Errorf("table %s not found", name)
}

func sqlQuery(ctx context.Context, fixture json.RawMessage, args arguments) (any, error) {
	query, err := args.required("sql")
	if err != nil {
		return nil, err
	}
	if err := ValidateQuery(query); err != nil {
		return nil, err
	}
	doc, err := decodeSQL(fixture)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, SQLTimeout)
	defer cancel()
	result, err := runQuery(ctx, doc, query)
	if ctx.Err() != nil {
		return nil, errors.New(MsgQueryTimeout)
	}
	return result, err
}

func runQuery(ctx context.Context, doc sqlFixture, query string) (any, error) {
	db, err := sql.Open(sqlDriver, sqlMemoryDSN)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if err := loadTables(ctx, conn, doc); err != nil {
		return nil, err
	}
	if _, err := conn.ExecContext(ctx, "PRAGMA query_only = ON"); err != nil {
		return nil, err
	}
	if err := limitValueLength(conn); err != nil {
		return nil, err
	}
	rows, err := conn.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("query failed: %s", err.Error())
	}
	defer rows.Close()
	return collectRows(ctx, rows)
}

func limitValueLength(conn *sql.Conn) error {
	if _, err := sqlite.Limit(conn, sqliteLimitLength, SQLValueLimit); err != nil {
		return err
	}
	_, err := sqlite.Limit(conn, sqliteLimitColumn, SQLColumnLimit)
	return err
}

func collectRows(ctx context.Context, rows *sql.Rows) (any, error) {
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	out := [][]any{}
	note := ""
	size := 0
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if len(out) == SQLRowLimit {
			note = MsgTruncated
			break
		}
		values := make([]any, len(columns))
		pointers := make([]any, len(columns))
		for i := range values {
			pointers[i] = &values[i]
		}
		if err := rows.Scan(pointers...); err != nil {
			return nil, err
		}
		for i, value := range values {
			if raw, ok := value.([]byte); ok {
				values[i] = string(raw)
			}
		}
		size += rowSize(values)
		if size > SQLResultLimit {
			note = MsgTooLarge
			break
		}
		out = append(out, values)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("query failed: %s", err.Error())
	}
	result := object{"columns": columns, "rows": out, "row_count": len(out), "truncated": note != ""}
	if note != "" {
		result["note"] = note
	}
	return result, nil
}

func loadTables(ctx context.Context, conn *sql.Conn, doc sqlFixture) error {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, table := range doc.Tables {
		if len(table.Columns) == 0 {
			continue
		}
		names := make([]string, len(table.Columns))
		defs := make([]string, len(table.Columns))
		marks := make([]string, len(table.Columns))
		for i, column := range table.Columns {
			names[i] = quoteIdent(column.Name)
			defs[i] = names[i]
			if safeColumnType.MatchString(column.Type) {
				defs[i] += " " + column.Type
			}
			marks[i] = "?"
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("CREATE TABLE %s (%s)", quoteIdent(table.Name), strings.Join(defs, ", "))); err != nil {
			return fmt.Errorf("load table %s: %w", table.Name, err)
		}
		insert, err := tx.PrepareContext(ctx, fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)", quoteIdent(table.Name), strings.Join(names, ", "), strings.Join(marks, ", ")))
		if err != nil {
			return err
		}
		for _, row := range table.Rows {
			values := make([]any, len(table.Columns))
			copy(values, row)
			for i, value := range values {
				if nested, ok := value.(map[string]any); ok {
					encoded, _ := json.Marshal(nested)
					values[i] = string(encoded)
				}
			}
			if _, err := insert.ExecContext(ctx, values...); err != nil {
				insert.Close()
				return fmt.Errorf("load table %s: %w", table.Name, err)
			}
		}
		insert.Close()
	}
	return tx.Commit()
}

func quoteIdent(name string) string { return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` }

func ValidateQuery(query string) error {
	stripped, statements := scanSQL(query)
	if statements != 1 {
		return errOneStatement
	}
	fields := strings.Fields(stripped)
	if len(fields) == 0 {
		return errOneStatement
	}
	first := strings.ToUpper(fields[0])
	if first != "SELECT" && first != "WITH" {
		return errOneStatement
	}
	return nil
}

func scanSQL(query string) (string, int) {
	var out strings.Builder
	statements := 0
	pending := false
	runes := []rune(query)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case r == '-' && i+1 < len(runes) && runes[i+1] == '-':
			for i < len(runes) && runes[i] != '\n' {
				i++
			}
			out.WriteByte(' ')
		case r == '/' && i+1 < len(runes) && runes[i+1] == '*':
			i += 2
			for i+1 < len(runes) && !(runes[i] == '*' && runes[i+1] == '/') {
				i++
			}
			i++
			out.WriteByte(' ')
		case r == '\'' || r == '"' || r == '`' || r == '[':
			closing := r
			if r == '[' {
				closing = ']'
			}
			out.WriteRune(r)
			for i++; i < len(runes); i++ {
				out.WriteRune(runes[i])
				if runes[i] == closing {
					if closing != ']' && i+1 < len(runes) && runes[i+1] == closing {
						i++
						out.WriteRune(runes[i])
						continue
					}
					break
				}
			}
			pending = true
		case r == ';':
			if pending {
				statements++
				pending = false
			}
			out.WriteByte(' ')
		default:
			if !isSpace(r) {
				pending = true
			}
			out.WriteRune(r)
		}
	}
	if pending {
		statements++
	}
	return out.String(), statements
}

func isSpace(r rune) bool {
	return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' || r == '\v'
}

func rowSize(values []any) int {
	size := 0
	for _, value := range values {
		if text, ok := value.(string); ok {
			size += len(text)
			continue
		}
		size += 16
	}
	return size
}
