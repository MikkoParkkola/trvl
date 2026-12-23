package flights

import "encoding/binary"

// protoField returns the bytes of length-delimited field number num at the
// top level of a protobuf message. The whole message must read cleanly and
// carry that field exactly once: a truncated message, an unknown wire type or
// a second, possibly conflicting, copy gives false, and so does a field
// number outside protobuf's range or the asked field in another wire type.
// Varint fields are stepped over.
func protoField(msg []byte, num uint64) ([]byte, bool) {
	var found []byte
	seen := false
	at := 0
	for at < len(msg) {
		key, used := binary.Uvarint(msg[at:])
		if used <= 0 {
			return nil, false
		}
		at += used
		// Field numbers run 1..2^29-1; the asked field must be bytes.
		if field := key >> 3; field == 0 || field > 1<<29-1 || (field == num && key&7 != 2) {
			return nil, false
		}
		switch key & 7 {
		case 0: // varint value
			_, used = binary.Uvarint(msg[at:])
			if used <= 0 {
				return nil, false
			}
			at += used
		case 2: // length-delimited value
			size, used := binary.Uvarint(msg[at:])
			if used <= 0 || size > varint(len(msg)-at-used) {
				return nil, false
			}
			start := at + used
			end := start + int(size) // #nosec G115 -- size <= len(msg)-start, checked above, so int(size) and end fit.
			if key>>3 == num {
				if seen {
					return nil, false
				}
				found, seen = msg[start:end], true
			}
			at = end
		default:
			return nil, false
		}
	}
	return found, seen
}
