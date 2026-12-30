// Command consumer is a deterministic native tool for temporary checkouts.
package main

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

func main() {
	f, err := os.OpenFile("calls", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		panic(err)
	}
	fmt.Fprintln(f, strings.Join(os.Args[1:], "|"))
	f.Close()
	switch os.Args[1] {
	case "pass":
	case "fail":
		os.Exit(23)
	case "noisy":
		fmt.Println("private-output", os.Args[2])
		fmt.Fprintln(os.Stderr, "private-output", os.Args[2])
	case "signal":
		syscall.Kill(os.Getpid(), syscall.SIGKILL)
	case "regroup":
		group, err := syscall.Getpgid(os.Getppid())
		if err != nil {
			panic(err)
		}
		if err := syscall.Setpgid(0, group); err != nil {
			panic(err)
		}
		time.Sleep(time.Second)
	case "tree", "detached", "linger", "late", "nested", "bridge":
		child := exec.Command(os.Args[0], "listen")
		child.Stdout, child.Stderr = os.Stdout, os.Stderr
		switch os.Args[1] {
		case "nested":
			child.Args[1] = "bridge"
		case "late", "bridge":
			child.Args = append(child.Args, "mark")
		case "detached", "linger":
			child.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		}
		if err := child.Start(); err != nil {
			panic(err)
		}
		switch os.Args[1] {
		case "bridge":
			// Leave the listener in the original group with a live parent
			// outside that group.
			if err := syscall.Setpgid(0, 0); err != nil {
				panic(err)
			}
		case "linger", "late", "nested":
			for {
				if _, err := os.Stat("ready"); err == nil {
					if len(os.Args) > 2 && os.Args[2] == "fail" {
						os.Exit(23)
					}
					return // The listener outlives the direct process and keeps both streams.
				}
				time.Sleep(5 * time.Millisecond)
			}
		}
		if err := child.Wait(); err != nil {
			panic(err)
		}
	case "listen":
		ln, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			panic(err)
		}
		defer ln.Close()
		ready := fmt.Sprintf("%d %d %s", os.Getppid(), os.Getpid(), ln.Addr())
		if err := os.WriteFile("ready.tmp", []byte(ready), 0600); err != nil {
			panic(err)
		}
		if err := os.Rename("ready.tmp", "ready"); err != nil {
			panic(err)
		}
		if len(os.Args) > 2 && os.Args[2] == "mark" {
			// A surviving helper can still act after the leader exits, before
			// the output drain limit. Leave evidence of that side effect.
			time.Sleep(180 * time.Millisecond)
			if err := os.WriteFile("late", []byte("ran"), 0600); err != nil {
				panic(err)
			}
		}
		time.Sleep(8 * time.Second) // Safety bound if the CLI fails to stop the tree.
	default:
		os.Exit(99)
	}
}
