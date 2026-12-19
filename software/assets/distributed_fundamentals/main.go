package main

import (
	"fmt"
	"os"
)

func main() {
	if len(os.Args) == 3 && os.Args[1] == "retry" && os.Args[2] == "before" {
		retryDemo(os.Stdout, beforeCommit)
		return
	}
	if len(os.Args) == 3 && os.Args[1] == "clocks" && os.Args[2] == "early" {
		clocksDemo(os.Stdout, true)
		return
	}
	if len(os.Args) == 2 {
		switch os.Args[1] {
		case "retry":
			retryDemo(os.Stdout, loseReply)
			return
		case "clocks":
			clocksDemo(os.Stdout, false)
			return
		case "raft":
			raftDemo(os.Stdout)
			return
		}
	}
	fmt.Fprintln(os.Stderr, "usage: go run . retry [before] | clocks [early] | raft")
	os.Exit(2)
}
