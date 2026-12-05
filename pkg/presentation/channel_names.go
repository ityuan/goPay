// Package presentation adds display names to already-authorized read responses.
package presentation

import (
	"bytes"
	"context"
	"encoding/json"
	"sort"
	"strconv"
	"time"

	"github.com/ityuan/goPay/pkg/rpcwire"
)

// ChannelNames resolves only channel IDs present in the authorized response.
// It preserves IDs and exact JSON numbers for API clients. Lookup failure must
// never turn an otherwise successful read into a failed financial operation.
func ChannelNames(ctx context.Context, raw json.RawMessage, client rpcwire.Client) json.RawMessage {
	if client.Conn == nil {
		return raw
	}
	call, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return withChannelNames(raw, func(ids []uint64) (map[string]string, error) {
		var names map[string]string
		e := client.Call(call, "channel.names", map[string]any{"ids": ids}, &names)
		return names, e
	})
}

func withChannelNames(raw json.RawMessage, lookup func([]uint64) (map[string]string, error)) json.RawMessage {
	var value any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if decoder.Decode(&value) != nil {
		return raw
	}
	ids := map[uint64]bool{}
	walk(value, func(row map[string]any) {
		for _, key := range []string{"channel_id", "ChannelID", "fixed_channel_id"} {
			if id, ok := channelID(row[key]); ok {
				ids[id] = true
			}
		}
	})
	if len(ids) == 0 {
		return raw
	}
	sorted := make([]uint64, 0, len(ids))
	for id := range ids {
		sorted = append(sorted, id)
	}
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	names := map[string]string{}
	for start := 0; start < len(sorted); start += 500 {
		end := start + 500
		if end > len(sorted) {
			end = len(sorted)
		}
		batch, e := lookup(sorted[start:end])
		if e != nil {
			break
		}
		for id, name := range batch {
			if name != "" {
				names[id] = name
			}
		}
	}
	if len(names) == 0 {
		return raw
	}
	walk(value, func(row map[string]any) {
		for _, pair := range [][2]string{{"channel_id", "channel_name"}, {"ChannelID", "channel_name"}, {"fixed_channel_id", "fixed_channel_name"}} {
			if id, ok := channelID(row[pair[0]]); ok {
				if name := names[strconv.FormatUint(id, 10)]; name != "" {
					row[pair[1]] = name
				}
			}
		}
	})
	encoded, e := json.Marshal(value)
	if e != nil {
		return raw
	}
	return encoded
}
func channelID(value any) (uint64, bool) {
	var raw string
	switch v := value.(type) {
	case json.Number:
		raw = v.String()
	case string:
		raw = v
	default:
		return 0, false
	}
	id, e := strconv.ParseUint(raw, 10, 64)
	return id, e == nil && id > 0
}
func walk(value any, visit func(map[string]any)) {
	switch v := value.(type) {
	case map[string]any:
		visit(v)
		for _, nested := range v {
			walk(nested, visit)
		}
	case []any:
		for _, nested := range v {
			walk(nested, visit)
		}
	}
}
