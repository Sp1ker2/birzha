// Package journal keeps commands on the disk. Nobody hears the result of a
// command before the command is safely there, so after a power cut the
// exchange remembers everything it has ever promised.
//
// A directory holds pairs: N.state is the state after N commands, N.log has
// the commands after it. A record is length, CRC-32 and JSON.
package journal

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"birzha/exchange/internal/market"
)

type Journal struct {
	dir  string
	file *os.File
	buf  []byte
}

const maxRecord = 16 << 20

var table = crc32.MakeTable(crc32.Castagnoli)

// Open rebuilds the state and gets ready to continue.
func Open(dir string) (*Journal, *market.State, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, nil, err
	}
	s, err := latest(dir)
	if err != nil {
		return nil, nil, err
	}
	path := name(dir, s.Seq, "log")
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, nil, err
	}
	good, err := replay(file, s)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", path, err)
	}
	// What is after the last whole record was never confirmed to anybody.
	if err := errors.Join(file.Truncate(good), file.Sync(), syncDir(dir)); err != nil {
		return nil, nil, err
	}
	if _, err := file.Seek(good, io.SeekStart); err != nil {
		return nil, nil, err
	}
	return &Journal{dir: dir, file: file}, s, nil
}

func latest(dir string) (*market.State, error) {
	names, err := filepath.Glob(filepath.Join(dir, "*.state"))
	if err != nil || len(names) == 0 {
		return market.New(), err
	}
	data, err := os.ReadFile(slices.Max(names))
	if err != nil {
		return nil, err
	}
	return market.Load(data)
}

// replay applies all whole records and returns where they end.
func replay(file *os.File, s *market.State) (int64, error) {
	info, err := file.Stat()
	if err != nil {
		return 0, err
	}
	in := bufio.NewReaderSize(file, 1<<20)
	good := int64(0)
	var head [8]byte
	for {
		if _, err := io.ReadFull(in, head[:]); err != nil {
			return good, unlessEnd(err)
		}
		size := binary.LittleEndian.Uint32(head[:])
		if size == 0 || size > maxRecord || good+8+int64(size) > info.Size() {
			return good, nil // the tail was not written completely
		}
		body := make([]byte, size)
		if _, err := io.ReadFull(in, body); err != nil {
			return good, unlessEnd(err)
		}
		if crc32.Checksum(body, table) != binary.LittleEndian.Uint32(head[4:]) {
			if rest, _ := in.Peek(1); len(rest) > 0 && wholeAfter(in) {
				return good, fmt.Errorf("record after %d is damaged, but there are good ones behind it", s.Seq)
			}
			return good, nil
		}
		var c market.Command
		if err := json.Unmarshal(body, &c); err != nil {
			return good, err
		}
		s.Apply(c)
		good += 8 + int64(size)
	}
}

// wholeAfter tells a damaged disk from a torn tail. Records behind the bad one
// were confirmed, and to drop them silently would be to lie.
func wholeAfter(in *bufio.Reader) bool {
	var head [8]byte
	if _, err := io.ReadFull(in, head[:]); err != nil {
		return false
	}
	size := binary.LittleEndian.Uint32(head[:])
	if size == 0 || size > maxRecord {
		return false
	}
	body := make([]byte, size)
	_, err := io.ReadFull(in, body)
	return err == nil && crc32.Checksum(body, table) == binary.LittleEndian.Uint32(head[4:])
}

func unlessEnd(err error) error {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return nil
	}
	return err
}

// Append adds a command; it is safe only after Sync.
func (j *Journal) Append(c market.Command) error {
	body, err := json.Marshal(c)
	if err != nil {
		return err
	}
	j.buf = binary.LittleEndian.AppendUint32(j.buf, uint32(len(body)))
	j.buf = binary.LittleEndian.AppendUint32(j.buf, crc32.Checksum(body, table))
	j.buf = append(j.buf, body...)
	return nil
}

// Sync writes everything appended with one disk operation.
func (j *Journal) Sync() error {
	if len(j.buf) == 0 {
		return nil
	}
	_, err := j.file.Write(j.buf)
	j.buf = j.buf[:0]
	return errors.Join(err, j.file.Sync())
}

// Rotate saves the state and starts a new log, so that the next start is
// quick. Call it after Sync. The previous pair is kept, older ones are removed.
func (j *Journal) Rotate(s *market.State) error {
	data, err := s.Save()
	if err != nil {
		return err
	}
	// The log first: a state without its log is fine, but the rename below is
	// what makes the new pair valid, so everything must exist before it.
	log, err := os.OpenFile(name(j.dir, s.Seq, "log"), os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	temp := filepath.Join(j.dir, "state.tmp")
	if err := errors.Join(log.Sync(), writeSync(temp, data)); err != nil {
		log.Close()
		return err
	}
	if err := errors.Join(os.Rename(temp, name(j.dir, s.Seq, "state")), syncDir(j.dir)); err != nil {
		log.Close()
		return err
	}
	old := j.file
	j.file = log
	return errors.Join(old.Close(), j.prune())
}

func (j *Journal) prune() error {
	names, err := filepath.Glob(filepath.Join(j.dir, "*.state"))
	if err != nil || len(names) < 2 {
		return err
	}
	slices.Sort(names)
	keep := filepath.Base(names[len(names)-2])
	all, err := os.ReadDir(j.dir)
	for _, e := range all {
		if number := strings.SplitN(e.Name(), ".", 2)[0]; isNumber(number) && number < strings.TrimSuffix(keep, ".state") {
			err = errors.Join(err, os.Remove(filepath.Join(j.dir, e.Name())))
		}
	}
	return err
}

func (j *Journal) Close() error { return errors.Join(j.Sync(), j.file.Close()) }

func isNumber(s string) bool { _, err := strconv.ParseInt(s, 10, 64); return err == nil }

func name(dir string, seq int64, kind string) string {
	return filepath.Join(dir, fmt.Sprintf("%015d.%s", seq, kind))
}

func writeSync(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	return errors.Join(err, f.Sync(), f.Close())
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}
