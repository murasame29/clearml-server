package platformapi

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

const (
	opReply = 1
	opQuery = 2004
	opMsg   = 2013
)

// fakeMongo is a minimal wire protocol server: tests register one handler per command name.
type fakeMongo struct {
	mu       sync.Mutex
	handlers map[string]func(cmd bson.M) bson.M
	commands []bson.M
}

func newFakeMongo(t *testing.T) (*fakeMongo, *mongo.Client) {
	t.Helper()
	f := &fakeMongo{handlers: map[string]func(bson.M) bson.M{}}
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
	uri := "mongodb://" + listener.Addr().String() + "/?directConnection=true&serverSelectionTimeoutMS=3000"
	client, err := mongo.Connect(options.Client().ApplyURI(uri).SetTimeout(5 * time.Second))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Disconnect(t.Context()) })
	return f, client
}

func (f *fakeMongo) on(name string, handler func(cmd bson.M) bson.M) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.handlers[name] = handler
}

// last returns the most recent command with the given name.
func (f *fakeMongo) last(t *testing.T, name string) bson.M {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.commands) - 1; i >= 0; i-- {
		if _, ok := f.commands[i][name]; ok {
			return f.commands[i]
		}
	}
	t.Fatalf("command %q was not sent", name)
	return nil
}

func (f *fakeMongo) serve(conn net.Conn) {
	defer conn.Close()
	for {
		var header [16]byte
		if _, err := io.ReadFull(conn, header[:]); err != nil {
			return
		}
		length := int(binary.LittleEndian.Uint32(header[0:4]))
		requestID := binary.LittleEndian.Uint32(header[4:8])
		opcode := binary.LittleEndian.Uint32(header[12:16])
		body := make([]byte, length-16)
		if _, err := io.ReadFull(conn, body); err != nil {
			return
		}
		var cmd bson.M
		switch opcode {
		case opQuery:
			rest := body[4:]
			end := 0
			for rest[end] != 0 {
				end++
			}
			rest = rest[end+1+8:]
			cmd = decodeDoc(rest)
		case opMsg:
			cmd = decodeMsg(body)
		default:
			return
		}
		reply := f.reply(cmd)
		payload, _ := bson.Marshal(reply)
		if _, err := conn.Write(frame(opcode, requestID, payload)); err != nil {
			return
		}
	}
}

func decodeDoc(raw []byte) bson.M {
	size := int(binary.LittleEndian.Uint32(raw[:4]))
	var doc bson.M
	_ = bson.Unmarshal(raw[:size], &doc)
	var ordered bson.D
	if err := bson.Unmarshal(raw[:size], &ordered); err == nil && len(ordered) > 0 {
		doc["$name"] = ordered[0].Key
	}
	return doc
}

func decodeMsg(body []byte) bson.M {
	rest := body[4:]
	var cmd bson.M
	for len(rest) > 0 {
		kind := rest[0]
		rest = rest[1:]
		if kind == 0 {
			size := int(binary.LittleEndian.Uint32(rest[:4]))
			cmd = decodeDoc(rest[:size])
			rest = rest[size:]
			continue
		}
		size := int(binary.LittleEndian.Uint32(rest[:4]))
		section := rest[4:size]
		rest = rest[size:]
		end := 0
		for section[end] != 0 {
			end++
		}
		identifier := string(section[:end])
		section = section[end+1:]
		var docs bson.A
		for len(section) > 0 {
			docSize := int(binary.LittleEndian.Uint32(section[:4]))
			docs = append(docs, decodeDoc(section[:docSize]))
			section = section[docSize:]
		}
		if cmd != nil {
			cmd[identifier] = docs
		}
	}
	return cmd
}

func frame(opcode, responseTo uint32, doc []byte) []byte {
	var out []byte
	if opcode == opQuery {
		out = make([]byte, 16+20+len(doc))
		binary.LittleEndian.PutUint32(out[12:], opReply)
		binary.LittleEndian.PutUint32(out[32:], 1)
		copy(out[36:], doc)
	} else {
		out = make([]byte, 16+5+len(doc))
		binary.LittleEndian.PutUint32(out[12:], opMsg)
		copy(out[21:], doc)
	}
	binary.LittleEndian.PutUint32(out[0:], uint32(len(out)))
	binary.LittleEndian.PutUint32(out[8:], responseTo)
	return out
}

func (f *fakeMongo) reply(cmd bson.M) bson.M {
	name, _ := cmd["$name"].(string)
	switch name {
	case "isMaster", "ismaster", "hello":
		return bson.M{
			"ismaster": true, "isWritablePrimary": true, "helloOk": true, "maxBsonObjectSize": int32(16777216),
			"maxMessageSizeBytes": int32(48000000), "maxWriteBatchSize": int32(100000), "minWireVersion": int32(0),
			"maxWireVersion": int32(21), "logicalSessionTimeoutMinutes": int32(30), "ok": 1.0,
		}
	}
	f.mu.Lock()
	f.commands = append(f.commands, cmd)
	handler := f.handlers[name]
	f.mu.Unlock()
	if handler != nil {
		return handler(cmd)
	}
	if name == "find" || name == "aggregate" {
		return batch(fmt.Sprint(cmd["$db"], ".", cmd[name]))
	}
	return bson.M{"ok": 1.0}
}

func batch(ns string, docs ...bson.M) bson.M {
	items := make(bson.A, len(docs))
	for i, doc := range docs {
		items[i] = doc
	}
	return bson.M{"ok": 1.0, "cursor": bson.M{"id": int64(0), "ns": ns, "firstBatch": items}}
}
