package main

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"strconv"
	"time"
	"unityperf/internal/capturectl"
)

func main() {
	if err := execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func execute() error {
	if len(os.Args) != 3 {
		return fmt.Errorf("usage: capturectl PID status|arm|scene|finish")
	}
	pid, err := strconv.Atoi(os.Args[1])
	if err != nil {
		return err
	}
	addr, err := capturectl.Address(pid)
	if err != nil {
		return err
	}
	c, err := net.DialTimeout("unix", addr, 2*time.Second)
	if err != nil {
		return err
	}
	defer c.Close()
	if err = json.NewEncoder(c).Encode(os.Args[2]); err != nil {
		return err
	}
	var reply capturectl.Reply
	if err = json.NewDecoder(c).Decode(&reply); err != nil {
		return err
	}
	if err = json.NewEncoder(os.Stdout).Encode(reply); err != nil {
		return err
	}
	if reply.Error != "" {
		return fmt.Errorf("%s", reply.Error)
	}
	return nil
}
