package main

import (
	"errors"
	"fmt"
	"math"
)

// moveBalance is the transaction lesson's reusable invariant. The relational
// layer calls it inside the same transaction as its history and index writes.
func moveBalance(tx *Tx, from, to, amount int64) error {
	if from == to || amount <= 0 {
		return errors.New("transfer needs different accounts and a positive amount")
	}
	source, ok := tx.Get(from)
	if !ok {
		return fmt.Errorf("account %d does not exist", from)
	}
	destination, ok := tx.Get(to)
	if !ok {
		return fmt.Errorf("account %d does not exist", to)
	}
	if source < amount {
		return errors.New("insufficient funds")
	}
	if destination < 0 || destination > math.MaxInt64-amount {
		return errors.New("invalid destination balance or balance overflow")
	}
	if err := tx.Put(from, source-amount); err != nil {
		return err
	}
	return tx.Put(to, destination+amount)
}
