// Command roomanswers runs trvl's room matcher over pairs of room offers and
// prints the answers for scripts/roomscore to score.
//
//	go run ./scripts/roomanswers < pairs.jsonl > answers.csv
package main

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/roommatch"
)

type offer struct {
	Name        string `json:"name"`
	Bed         string `json:"bed"`
	Description string `json:"description"`
	FloorSize   string `json:"floorsize"` // square feet when it has no unit
}

type pair struct {
	ID         string   `json:"id"`
	First      offer    `json:"first"`
	Second     offer    `json:"second"`
	ListFirst  []string `json:"list_first"` // every room of that seller, as "name [bed]"
	ListSecond []string `json:"list_second"`
}

func main() {
	if err := answer(os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "roomanswers:", err)
		os.Exit(1)
	}
}

func answer(in io.Reader, out io.Writer) error {
	w := csv.NewWriter(out)
	if err := w.Write([]string{"pair", "answer", "reason"}); err != nil {
		return err
	}
	for dec := json.NewDecoder(in); ; {
		var p pair
		if err := dec.Decode(&p); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return err
		}
		a, b := read(p.First), read(p.Second)
		said, why := roommatch.Compare(a, b, readList(p.ListFirst, p.First, a), readList(p.ListSecond, p.Second, b))
		if err := w.Write([]string{p.ID, string(said), string(why)}); err != nil {
			return err
		}
	}
	w.Flush()
	return w.Error()
}

func read(o offer) roommatch.Room {
	size := o.FloorSize
	if size != "" && strings.Trim(size, "0123456789.,") == "" {
		size += " sq ft"
	}
	return roommatch.Read(roommatch.Offer{Name: o.Name, Bed: o.Bed, Text: o.Description, Size: size})
}

// readList reads a seller's list. The list has no descriptions, so the offer
// being compared stands in for its own line; otherwise it would look like
// another room of the same name. A second such line is another room.
func readList(lines []string, o offer, room roommatch.Room) []roommatch.Room {
	var rooms []roommatch.Room
	found := false
	for _, line := range lines {
		name, bed := line, ""
		if i := strings.LastIndex(line, " ["); i >= 0 && strings.HasSuffix(line, "]") {
			name, bed = line[:i], line[i+2:len(line)-1]
		}
		if !found && name == o.Name && bed == o.Bed {
			found = true
			rooms = append(rooms, room)
		} else {
			rooms = append(rooms, read(offer{Name: name, Bed: bed}))
		}
	}
	return rooms
}
