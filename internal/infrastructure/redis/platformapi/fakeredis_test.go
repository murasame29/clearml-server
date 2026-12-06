package platformapi

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

// fakeRedis is a minimal in-process RESP server covering the commands used by the stores.
type fakeRedis struct {
	mu      sync.Mutex
	strings map[string]string
	ttls    map[string]time.Duration
	zsets   map[string]map[string]float64
}

func newFakeRedis(t *testing.T) (*fakeRedis, *redis.Client) {
	t.Helper()
	f := &fakeRedis{strings: map[string]string{}, ttls: map[string]time.Duration{}, zsets: map[string]map[string]float64{}}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go f.serve(conn)
		}
	}()
	client := redis.NewClient(&redis.Options{Addr: listener.Addr().String(), Protocol: 2, DisableIdentity: true})
	t.Cleanup(func() { _ = client.Close() })
	return f, client
}

func (f *fakeRedis) serve(conn net.Conn) {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	for {
		args, err := readCommand(reader)
		if err != nil {
			return
		}
		f.mu.Lock()
		reply := f.exec(args)
		f.mu.Unlock()
		if _, err := io.WriteString(conn, reply); err != nil {
			return
		}
	}
}

func readCommand(r *bufio.Reader) ([]string, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return nil, fmt.Errorf("read command: read string: %w", err)
	}
	count, _ := strconv.Atoi(strings.TrimSpace(line[1:]))
	args := make([]string, 0, count)
	for range count {
		header, err := r.ReadString('\n')
		if err != nil {
			return nil, fmt.Errorf("read command: read string: %w", err)
		}
		size, _ := strconv.Atoi(strings.TrimSpace(header[1:]))
		buf := make([]byte, size+2)
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, fmt.Errorf("read command: read full: %w", err)
		}
		args = append(args, string(buf[:size]))
	}
	return args, nil
}

func bulk(s string) string { return fmt.Sprintf("$%d\r\n%s\r\n", len(s), s) }

func array(items []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "*%d\r\n", len(items))
	for _, item := range items {
		b.WriteString(bulk(item))
	}
	return b.String()
}

func globToRegexp(glob string) *regexp.Regexp {
	var b strings.Builder
	b.WriteString("^")
	for _, r := range glob {
		switch r {
		case '*':
			b.WriteString(".*")
		case '?':
			b.WriteString(".")
		default:
			b.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	b.WriteString("$")
	return regexp.MustCompile(b.String())
}

func (f *fakeRedis) sortedMembers(key string) []string {
	var members []string
	for member := range f.zsets[key] {
		members = append(members, member)
	}
	sort.Slice(members, func(i, j int) bool {
		a, b := f.zsets[key][members[i]], f.zsets[key][members[j]]
		if a != b {
			return a < b
		}
		return members[i] < members[j]
	})
	return members
}

func (f *fakeRedis) exec(args []string) string {
	switch strings.ToUpper(args[0]) {
	case "GET":
		if v, ok := f.strings[args[1]]; ok {
			return bulk(v)
		}
		return "$-1\r\n"
	case "SETEX":
		seconds, _ := strconv.Atoi(args[2])
		f.strings[args[1]] = args[3]
		f.ttls[args[1]] = time.Duration(seconds) * time.Second
		return "+OK\r\n"
	case "DEL":
		var deleted int
		for _, key := range args[1:] {
			if _, ok := f.strings[key]; ok {
				delete(f.strings, key)
				deleted++
			}
		}
		return fmt.Sprintf(":%d\r\n", deleted)
	case "EXPIRE":
		seconds, _ := strconv.Atoi(args[2])
		f.ttls[args[1]] = time.Duration(seconds) * time.Second
		return ":1\r\n"
	case "ZADD":
		if f.zsets[args[1]] == nil {
			f.zsets[args[1]] = map[string]float64{}
		}
		score, _ := strconv.ParseFloat(args[2], 64)
		f.zsets[args[1]][args[3]] = score
		return ":1\r\n"
	case "ZREM":
		var removed int
		for _, member := range args[2:] {
			if _, ok := f.zsets[args[1]][member]; ok {
				delete(f.zsets[args[1]], member)
				removed++
			}
		}
		return fmt.Sprintf(":%d\r\n", removed)
	case "ZREMRANGEBYSCORE":
		min, _ := strconv.ParseFloat(args[2], 64)
		max, _ := strconv.ParseFloat(args[3], 64)
		var removed int
		for member, score := range f.zsets[args[1]] {
			if score >= min && score <= max {
				delete(f.zsets[args[1]], member)
				removed++
			}
		}
		return fmt.Sprintf(":%d\r\n", removed)
	case "ZRANGE":
		return array(f.sortedMembers(args[1]))
	case "SCAN":
		match := "*"
		for i := 2; i+1 < len(args); i++ {
			if strings.EqualFold(args[i], "MATCH") {
				match = args[i+1]
			}
		}
		re := globToRegexp(match)
		var keys []string
		for key := range f.strings {
			if re.MatchString(key) {
				keys = append(keys, key)
			}
		}
		sort.Strings(keys)
		return "*2\r\n" + bulk("0") + array(keys)
	}
	return "-ERR unknown command '" + args[0] + "'\r\n"
}
