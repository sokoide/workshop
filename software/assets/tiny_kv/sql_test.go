package main

import (
	"reflect"
	"testing"
)

func TestSQLPlansAndProjection(t *testing.T) {
	db, err := Open(base(t, "", 2))
	check(t, err)
	defer db.Close()
	run := func(s string) SQLResult {
		t.Helper()
		r, e := ExecuteSQL(db, s)
		check(t, e)
		return r
	}
	run("InSeRt INTO accounts (ID, balance) VALUES (1, 100);")
	run("insert into accounts values(2, 50)")
	check(t, db.Transfer(1, 1, 2, 20))
	check(t, db.Transfer(2, 2, 1, 5))
	check(t, db.Transfer(3, 1, 2, 7))
	const query = "select amount, id from transfers where FROM_ID = 1;"
	want := [][]int64{{20, 1}, {7, 3}}
	projected := func(r SQLResult) {
		t.Helper()
		if !reflect.DeepEqual(r.Columns, []string{"amount", "id"}) || !reflect.DeepEqual(r.Rows, want) {
			t.Fatalf("projection changed: %+v", r)
		}
	}
	scan := run(query)
	projected(scan)
	if scan.Plan != "TableScan(transfers)" || scan.RowsRead != 3 || scan.IndexEntriesRead != 0 {
		t.Fatalf("scan: %+v", scan)
	}
	run("CREATE INDEX transfers_from ON transfers(from_id);")
	explain := run("explain " + query)
	if explain.Plan != "IndexScan(transfers.from_id)" || len(explain.Rows) != 0 || explain.RowsRead != 0 || explain.IndexEntriesRead != 0 {
		t.Fatalf("EXPLAIN ran the query or got wrong plan: %+v", explain)
	}
	index := run(query)
	projected(index)
	if index.Plan != explain.Plan || index.RowsRead != 2 || index.IndexEntriesRead != 2 {
		t.Fatalf("index: %+v", index)
	}
	for _, tc := range []struct {
		q, plan string
		rows    [][]int64
	}{
		{"select * from accounts", "TableScan(accounts)", [][]int64{{1, 78}, {2, 72}}},
		{"select balance from accounts where id=2", "PrimaryKeyLookup(accounts.id)", [][]int64{{72}}},
		{"select * from transfers where id=2", "PrimaryKeyLookup(transfers.id)", [][]int64{{2, 2, 1, 5}}},
	} {
		got := run(tc.q)
		if got.Plan != tc.plan || !reflect.DeepEqual(got.Rows, tc.rows) || run("EXPLAIN "+tc.q).Plan != tc.plan {
			t.Fatalf("%s: %+v", tc.q, got)
		}
	}
	if got := run("select id from accounts where id=-1"); len(got.Rows) != 0 {
		t.Fatalf("missing key: %+v", got)
	}
}

func TestSQLRejectsInvalidBeforeMutation(t *testing.T) {
	db, err := Open(base(t, "", 2))
	check(t, err)
	defer db.Close()
	for _, q := range []string{
		"", "select", "select * from", "select * from unknown", "select id, from accounts",
		"select id from accounts where", "select id from accounts where id =",
		"select amount from accounts", "select * from transfers where bogus=42",
		"select * from accounts where id=9223372036854775808", "select * from accounts where id=1.0",
		"select * from accounts where id=-", "select id from transfers where id=0 OR id=1",
		"select * from accounts;;", "select * from accounts order by id",
		"EXPLAIN INSERT INTO accounts VALUES(1,50)", "CREATE INDEX bad_name ON transfers(from_id)",
		"create index transfers_from on accounts(id)", "create table accounts",
		"insert into accounts values(1,90); select * from accounts", "insert into accounts values(1,90,3)",
		"insert into accounts(balance,id) values(90,1)", "insert into transfers values(1,2,3,4)",
	} {
		if _, e := ExecuteSQL(db, q); e == nil {
			t.Errorf("accepted: %s", q)
		}
	}
	r, e := ExecuteSQL(db, "select * from accounts")
	check(t, e)
	if len(r.Rows) != 0 {
		t.Fatalf("invalid statement inserted data: %+v", r)
	}
	_, e = ExecuteSQL(db, "insert into accounts values(1,20)")
	check(t, e)
	if _, e = ExecuteSQL(db, "insert into accounts values(1,100)"); e == nil {
		t.Fatal("duplicate account replaced")
	}
	r, e = ExecuteSQL(db, "select balance from accounts where id=1")
	check(t, e)
	if !reflect.DeepEqual(r.Rows, [][]int64{{20}}) {
		t.Fatalf("PK constraint failed: %+v", r)
	}
}

func TestSQLExplainRequiresOpenDB(t *testing.T) {
	db, err := Open(base(t, "", 2))
	check(t, err)
	check(t, db.Close())
	for _, q := range []string{
		"EXPLAIN SELECT * FROM accounts",
		"EXPLAIN SELECT * FROM transfers WHERE id = 1",
		"EXPLAIN SELECT * FROM transfers WHERE from_id = 1",
	} {
		if _, err := ExecuteSQL(db, q); err == nil {
			t.Errorf("planned against closed DB: %s", q)
		}
	}
}
