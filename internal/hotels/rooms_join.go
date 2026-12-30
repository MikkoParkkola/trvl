package hotels

import (
	"cmp"
	"reflect"
	"strconv"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/roommatch"
)

// writtenRoom is a room as one source wrote it, before a join copied another
// seller's facts into it.
type writtenRoom struct {
	source string
	room   roommatch.Room
	row    RoomType
}

// OwnFacts is the row as its own seller described it: after a join, r can carry
// another seller's bed, size or guest limit, which must not decide which rates
// are one room.
func (r RoomType) OwnFacts() RoomType {
	if len(r.written) > 0 {
		return r.written[0].row
	}
	return r
}

// distinctRoom is one room of a list: every row of it, and what each seller
// folded into those rows wrote.
type distinctRoom struct {
	rows    []int
	written []writtenRoom
}

// asWritten returns the original readings behind a row. It returns none for a
// row whose name is not the seller's: that name says nothing about the room.
func asWritten(r RoomType) []writtenRoom {
	if len(r.written) > 0 {
		return r.written
	}
	if r.nameInvented || cmp.Or(r.MatchConfidence, models.RoomInventoryMatchExact) != models.RoomInventoryMatchExact {
		return nil
	}
	offer := roommatch.Offer{Name: r.Name, Text: r.Description}
	// A bed or size that trvl took from the name or the text is a guess ("double
	// or twin" became one of the two). The matcher reads those fields itself.
	if r.BedType != extractBedType(r.Name) && r.BedType != extractBedType(r.Description) {
		offer.Bed = r.BedType
	}
	if r.SizeM2 > 0 && r.SizeM2 != extractSizeM2(r.Description) {
		offer.Size = strconv.FormatFloat(r.SizeM2, 'f', -1, 64) + " m2"
	}
	if r.guestsStated && r.MaxGuests > 0 {
		offer.Bed += " | Sleeps " + strconv.Itoa(r.MaxGuests)
	}
	return []writtenRoom{{source: r.Source, room: roommatch.Read(offer), row: r}}
}

// distinctRooms puts the rates of one room together, so that they are not
// mistaken for rival candidates.
func distinctRooms(rows []RoomType) []distinctRoom {
	var out []distinctRoom
next:
	for i, r := range rows {
		written := asWritten(r)
		if len(written) == 0 {
			continue
		}
		for j := range out {
			if first := out[j].written[0]; first.source == written[0].source && reflect.DeepEqual(first.room, written[0].room) {
				out[j].rows = append(out[j].rows, i)
				out[j].written = append(out[j].written, written[1:]...)
				continue next
			}
		}
		out = append(out, distinctRoom{rows: []int{i}, written: append([]writtenRoom(nil), written...)})
	}
	return out
}

// bySource collects what each source lists at this hotel.
func bySource(rooms []distinctRoom) map[string][]roommatch.Room {
	lists := make(map[string][]roommatch.Room)
	for _, r := range rooms {
		for _, w := range r.written {
			lists[w.source] = append(lists[w.source], w.room)
		}
	}
	return lists
}

// sameRooms maps rows of extra to the base row they join. Two rooms join only
// when each is the other's single candidate: with a second one, either choice
// is a guess, and it would depend on the order of the lists.
func sameRooms(base, extra []RoomType) map[int]int {
	a, b := distinctRooms(base), distinctRooms(extra)
	listsA, listsB := bySource(a), bySource(b)
	countA, countB := make([]int, len(a)), make([]int, len(b))
	var pairs [][2]int
	for i := range a {
		for j := range b {
			if isSameRoom(a[i], b[j], listsA, listsB) {
				countA[i]++
				countB[j]++
				pairs = append(pairs, [2]int{i, j})
			}
		}
	}
	joins := make(map[int]int)
	for _, p := range pairs {
		if countA[p[0]] == 1 && countB[p[1]] == 1 {
			for _, row := range b[p[1]].rows {
				joins[row] = a[p[0]].rows[0]
			}
		}
	}
	return joins
}

// isSameRoom needs one seller pair that is the same and none that differs.
func isSameRoom(a, b distinctRoom, listsA, listsB map[string][]roommatch.Room) bool {
	same := false
	for _, x := range a.written {
		for _, y := range b.written {
			switch answer, _ := roommatch.Compare(x.room, y.room, listsA[x.source], listsB[y.source]); answer {
			case roommatch.Different:
				return false
			case roommatch.Same:
				same = true
			}
		}
	}
	return same
}
