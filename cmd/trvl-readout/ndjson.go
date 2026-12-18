package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
)

type receiverLine struct {
	Project    string `json:"project"`
	Event      string `json:"event"`
	InstallID  string `json:"install_id"`
	UsageDay   string `json:"usage_day"`
	UsageNonce string `json:"usage_nonce"`
	Usage      string `json:"usage"`
}

// ReadNDJSON keeps the usage reports of project trvl from the reference
// receiver's file, which also holds heartbeats. A line that is not JSON ends
// the read with its line number.
func ReadNDJSON(r io.Reader) ([]Row, error) {
	var rows []Row
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for n := 1; sc.Scan(); n++ {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var l receiverLine
		if err := json.Unmarshal(line, &l); err != nil {
			return nil, fmt.Errorf("line %d: %w", n, err)
		}
		if l.Project == "trvl" && l.Event == "usage" {
			rows = append(rows, Row{Install: l.InstallID, Day: l.UsageDay, Nonce: l.UsageNonce, Usage: l.Usage})
		}
	}
	return rows, sc.Err()
}
