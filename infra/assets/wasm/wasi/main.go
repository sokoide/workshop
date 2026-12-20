// duration is a WASI command. Only the host knows which directory backs /timings.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

const timingFile = "/timings/last.txt"

func readTotal(r io.Reader) (uint64, error) {
	b, err := io.ReadAll(io.LimitReader(r, 129))
	if err != nil {
		return 0, err
	}
	fields := strings.Fields(string(b))
	if len(b) > 128 || len(fields) != 2 {
		return 0, errors.New("expected two durations in whole seconds (0..65535)")
	}
	var total uint64
	for _, field := range fields {
		n, err := strconv.ParseUint(field, 10, 16)
		if err != nil {
			return 0, errors.New("expected two durations in whole seconds (0..65535)")
		}
		total += n
	}
	return total, nil
}

func run(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: duration sum|save|load")
	}
	switch args[0] {
	case "sum", "save":
		total, err := readTotal(os.Stdin)
		if err != nil {
			return err
		}
		result := fmt.Sprintf("%d\n", total)
		if args[0] == "save" {
			if err := os.WriteFile(timingFile, []byte(result), 0600); err != nil {
				return fmt.Errorf("cannot save %s: %w", timingFile, err)
			}
		}
		_, err = fmt.Print(result)
		return err
	case "load":
		b, err := os.ReadFile(timingFile)
		if err != nil {
			return fmt.Errorf("cannot load %s: %w", timingFile, err)
		}
		_, err = os.Stdout.Write(b)
		return err
	default:
		return errors.New("usage: duration sum|save|load")
	}
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
