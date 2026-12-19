package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

const usage = `usage:
  tinykv build DIR CHUNK < pairs.txt
  tinykv put DIR KEY VALUE [KEY VALUE ...]
  tinykv scan DIR LOW HIGH
  tinykv account DIR ID BALANCE
  tinykv balance DIR ID
  tinykv transfer DIR ID FROM TO AMOUNT
  tinykv history DIR [FROM]
  tinykv sql DIR 'STATEMENT'`

func run(args []string, in io.Reader, out io.Writer) (err error) {
	if len(args) < 2 {
		return errors.New(usage)
	}
	op, dir := args[0], args[1]
	args = args[2:]
	if op == "build" && len(args) == 1 {
		n, e := strconv.Atoi(args[0])
		if e != nil {
			return e
		}
		return Build(dir, in, n)
	}
	switch op {
	case "put":
		if len(args) < 2 || len(args)%2 != 0 {
			return errors.New(usage)
		}
	case "scan", "account":
		if len(args) != 2 {
			return errors.New(usage)
		}
	case "balance", "sql":
		if len(args) != 1 {
			return errors.New(usage)
		}
	case "transfer":
		if len(args) != 4 {
			return errors.New(usage)
		}
	case "history":
		if len(args) > 1 {
			return errors.New(usage)
		}
	default:
		return errors.New(usage)
	}
	var nums []int64
	if op != "sql" {
		for _, arg := range args {
			n, err := strconv.ParseInt(arg, 10, 64)
			if err != nil {
				return err
			}
			nums = append(nums, n)
		}
	}
	db, e := Open(dir)
	if e != nil {
		return e
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	switch op {
	case "sql":
		return printSQL(db, args[0], out)
	case "account":
		return db.CreateAccount(nums[0], nums[1])
	case "balance":
		balance, ok, err := db.AccountBalance(nums[0])
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("account %d does not exist", nums[0])
		}
		_, err = fmt.Fprintln(out, nums[0], balance)
		return err
	case "transfer":
		return db.Transfer(nums[0], nums[1], nums[2], nums[3])
	case "history":
		var from *int64
		if len(nums) == 1 {
			from = &nums[0]
		}
		rows, _, err := db.QueryTransfers(from)
		if err != nil {
			return err
		}
		for _, row := range rows {
			if _, err = fmt.Fprintln(out, row.ID, row.FromID, row.ToID, row.Amount); err != nil {
				return err
			}
		}
		return nil
	case "scan":
		scanErr := db.Scan(nums[0], nums[1], func(p Pair) {
			if err == nil {
				_, err = fmt.Fprintln(out, p.Key, p.Value)
			}
		})
		return errors.Join(err, scanErr)
	}
	pairs := make([]Pair, 0, len(nums)/2)
	for i := 0; i < len(nums); i += 2 {
		pairs = append(pairs, Pair{nums[i], nums[i+1]})
	}
	return db.Commit(pairs)
}
func printSQL(db *DB, statement string, out io.Writer) error {
	r, err := ExecuteSQL(db, statement)
	if err != nil {
		return err
	}
	if r.Message != "" {
		if _, err = fmt.Fprintln(out, r.Message); err != nil {
			return err
		}
	}
	if r.Plan != "" {
		if _, err = fmt.Fprintln(out, "plan:", r.Plan); err != nil {
			return err
		}
	}
	if len(r.Columns) != 0 {
		if _, err = fmt.Fprintln(out, strings.Join(r.Columns, " ")); err != nil {
			return err
		}
		for _, row := range r.Rows {
			values := make([]string, 0, len(row))
			for _, value := range row {
				values = append(values, strconv.FormatInt(value, 10))
			}
			if _, err = fmt.Fprintln(out, strings.Join(values, " ")); err != nil {
				return err
			}
		}
		_, err = fmt.Fprintf(out, "rows_read=%d index_entries_read=%d\n", r.RowsRead, r.IndexEntriesRead)
	}
	return err
}

func main() {
	if e := run(os.Args[1:], os.Stdin, os.Stdout); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
