package casino

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"strconv"
)

// seedStream is the provably fair source every game draws from: 4-byte
// big-endian values read in order from HMAC-SHA256 blocks (key = server
// seed, message = message(block)), both seeds taken as UTF-8 strings.
type seedStream struct {
	serverSeed string
	message func(block int) string
	block int
	digest []byte
	offset int
}

// newRoundsStream reads HMAC(server, client), then HMAC(server, client+":1"),
// ":2", … — the roulette's and the ticket number's stream.
func newRoundsStream(serverSeed string, clientSeed string) *seedStream {
	return &seedStream{serverSeed: serverSeed, message: func(block int) string {
		if (block == 0) {
			return clientSeed
		}
		return clientSeed + ":" + strconv.Itoa(block)
	}}
}

// newLabeledStream reads HMAC(server, client+":"+label+":0"), ":1", … —
// an independent stream for a secondary draw (e.g. a ticket's layout).
func newLabeledStream(serverSeed string, clientSeed string, label string) *seedStream {
	return &seedStream{serverSeed: serverSeed, message: func(block int) string {
		return clientSeed + ":" + label + ":" + strconv.Itoa(block)
	}}
}

func (s *seedStream) next() uint32 {
	if (s.digest == nil || s.offset+4 > len(s.digest)) {
		mac := hmac.New(sha256.New, []byte(s.serverSeed))
		mac.Write([]byte(s.message(s.block)))
		s.digest = mac.Sum(nil)
		s.block++
		s.offset = 0
	}

	value := binary.BigEndian.Uint32(s.digest[s.offset:s.offset+4])
	s.offset += 4

	return value
}

// below returns a uniformly random integer in [0, n): values at or above
// the largest multiple of n that fits in 32 bits are skipped, so every
// result is exactly equally likely.
func (s *seedStream) below(n int) int {
	acceptBelow := uint64(1<<32) / uint64(n) * uint64(n)
	for {
		if value := uint64(s.next()); (value < acceptBelow) {
			return int(value % uint64(n))
		}
	}
}
