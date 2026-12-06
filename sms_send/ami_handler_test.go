package main

import (
	"bufio"
	"fmt"
	"net"
	"strings"
	"testing"
)

func readTestAction(r *bufio.Reader) map[string]string {
	fields := make(map[string]string)
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return fields
		}
		line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		if line == "" {
			return fields
		}
		k, v, _ := strings.Cut(line, ": ")
		fields[k] = v
	}
}

func TestSendSMSKeepsTextInsideOneAMIMessage(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	got := make(chan map[string]string, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		fmt.Fprint(c, "Asterisk Call Manager/5.0\r\n")
		r := bufio.NewReader(c)
		login := readTestAction(r)
		fmt.Fprintf(c, "Response: Success\r\nActionID: %s\r\n\r\n", login["ActionID"])
		action := readTestAction(r)
		got <- action
		fmt.Fprintf(c, "Response: Success\r\nActionID: %s\r\nMessage: SMS queued for send\r\n\r\n", action["ActionID"])
	}()
	host, port, _ := net.SplitHostPort(ln.Addr().String())
	message := "中文验证码\nAction: Command\r\nCommand: dangerous\t'\" `touch marker` $(touch marker) \\n"
	_, err = SendSMS(&AMIConfig{Host: host, Port: port, Username: "test", Secret: "test"}, "quectel0", "10086", message)
	if err != nil {
		t.Fatal(err)
	}
	a := <-got
	if a["Action"] != "QuectelSendSMS" || a["Command"] != "" {
		t.Fatalf("message escaped its AMI field: %#v", a)
	}
	want := "中文验证码\\nAction: Command\\r\\nCommand: dangerous\\t'\" `touch marker` $(touch marker) \\\\n"
	if a["Message"] != want {
		t.Fatalf("message changed: got %q want %q", a["Message"], want)
	}
}

func TestRejectAMIDelimiterInjection(t *testing.T) {
	for _, tc := range [][3]string{{"quectel0\r\nAction: Command", "10086", "hello"}, {"quectel0", "10086\nAction: Command", "hello"}, {"quectel0", "10086", "hello\x00world"}} {
		if validateSMSInput(tc[0], tc[1], tc[2]) == nil {
			t.Fatal("unsafe input accepted")
		}
	}
}

func TestAuthenticationFailsClosed(t *testing.T) {
	t.Setenv("FORWARD_SECRET", "")
	if validateSecret("") == nil {
		t.Fatal("empty server key disabled authentication")
	}
	t.Setenv("FORWARD_SECRET", "correct")
	if validateSecret("wrong") == nil || validateSecret("correct") != nil {
		t.Fatal("authentication mismatch")
	}
}
