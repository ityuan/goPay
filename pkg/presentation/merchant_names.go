package presentation

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/ityuan/goPay/pkg/rpcwire"
	"sort"
	"strconv"
	"time"
)

// MerchantNames resolves only IDs in an already-authorized response, preserving
// ID fields and exact numbers for clients. Lookup failure does not fail the read.
func MerchantNames(ctx context.Context, raw json.RawMessage, client rpcwire.Client) json.RawMessage {
	if client.Conn == nil {
		return raw
	}
	call, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return withMerchantNames(raw, func(ids []uint64) (map[string]string, error) {
		var names map[string]string
		e := client.Call(call, "merchant.names", map[string]any{"ids": ids}, &names)
		return names, e
	})
}
func withMerchantNames(raw json.RawMessage, lookup func([]uint64) (map[string]string, error)) json.RawMessage {
	var value any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if decoder.Decode(&value) != nil {
		return raw
	}
	ids := map[uint64]bool{}
	walk(value, func(row map[string]any) {
		for _, key := range []string{"merchant_id", "MerchantID"} {
			if id, ok := channelID(row[key]); ok {
				if name, ok := row["merchant_name"].(string); ok && name != "" && name != "商户名称暂不可用" {
					continue
				}
				ids[id] = true
			}
		}
	})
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
	walk(value, func(row map[string]any) {
		for _, key := range []string{"merchant_id", "MerchantID"} {
			if id, ok := channelID(row[key]); ok {
				if name := names[strconv.FormatUint(id, 10)]; name != "" {
					row["merchant_name"] = name
				}
			} else if zero, ok := row[key].(json.Number); ok && zero.String() == "0" {
				if _, exists := row["merchant_name"]; !exists {
					row["merchant_name"] = "平台"
				}
			}
		}
	})
	result, e := json.Marshal(value)
	if e != nil {
		return raw
	}
	return result
}
