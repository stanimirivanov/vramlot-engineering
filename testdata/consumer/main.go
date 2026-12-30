// Command consumer is a deterministic native tool for temporary checkouts.
package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func state(name string) string {
	return filepath.Join(os.Getenv("VRAMLOT_TEST_STATE"), name)
}

func main() {
	f, err := os.OpenFile(state("calls"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		panic(err)
	}
	fmt.Fprintln(f, strings.Join(os.Args[1:], "|"))
	f.Close()
	switch os.Args[1] {
	case "pass":
	case "--version", "check-root":
		// Model a tool that selects a version from PWD.
		root, err := os.Readlink("/proc/self/cwd")
		if err != nil {
			panic(err)
		}
		version := "v20.0.0"
		if os.Getenv("PWD") != root {
			version = "v18.0.0"
		}
		if os.Args[1] == "--version" {
			fmt.Println(version)
		} else if version != "v20.0.0" {
			os.Exit(23)
		}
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
	case "tree", "detached", "linger", "late", "nested", "bridge", "orphan", "detached-orphan", "parent", "writer":
		child := exec.Command(os.Args[0], "listen")
		child.Stdout, child.Stderr = os.Stdout, os.Stderr
		switch os.Args[1] {
		case "orphan", "detached-orphan":
			child.Args[1] = "parent"
			child.SysProcAttr = &syscall.SysProcAttr{Setsid: os.Args[1] == "detached-orphan"}
		case "parent":
			child.Args = append(child.Args, "orphan", fmt.Sprint(os.Getppid()))
		case "writer":
			child.Args = append(child.Args, "writer")
		case "nested":
			child.Args[1] = "bridge"
		case "bridge":
			child.Args = append(child.Args, "mark", fmt.Sprint(os.Getppid()))
		case "late":
			child.Args = append(child.Args, "mark")
		case "detached", "linger":
			child.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
			if os.Args[1] == "detached" {
				child.Args = append(child.Args, "detached")
			}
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
		case "linger", "late", "nested", "orphan", "detached-orphan", "writer":
			for {
				if _, err := os.Stat(state("ready")); err == nil {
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
		var mode string
		if len(os.Args) > 2 {
			mode = os.Args[2]
		}
		parent := os.Getppid()
		leader := fmt.Sprint(parent)
		if len(os.Args) > 3 {
			// A nested listener also records the leader that started its parent.
			leader = os.Args[3]
		}
		if mode == "writer" {
			signal.Ignore(syscall.SIGPIPE)
		}
		ready := fmt.Sprintf("%s %d %d %s", leader, parent, os.Getpid(), ln.Addr())
		if err := os.WriteFile(state("ready.tmp"), []byte(ready), 0600); err != nil {
			panic(err)
		}
		if err := os.Rename(state("ready.tmp"), state("ready")); err != nil {
			panic(err)
		}
		// Record a side effect as soon as the helper observes teardown.
		deadline := time.Now().Add(8 * time.Second)
		switch mode {
		case "orphan", "detached":
			for os.Getppid() == parent && time.Now().Before(deadline) {
				time.Sleep(100 * time.Microsecond)
			}
			if mode == "detached" {
				// Allow time for adoption, less than the output drain limit.
				time.Sleep(100 * time.Millisecond)
			}
		case "writer":
			for time.Now().Before(deadline) {
				if _, err := os.Stdout.Write([]byte("x")); errors.Is(err, syscall.EPIPE) {
					break
				} else if err != nil {
					panic(err)
				}
			}
		case "mark":
			time.Sleep(180 * time.Millisecond)
		default:
			time.Sleep(8 * time.Second) // Safety bound if the CLI fails to stop the tree.
			return
		}
		if err := os.WriteFile(state("late"), []byte("ran"), 0600); err != nil {
			panic(err)
		}
	default:
		os.Exit(99)
	}
}
