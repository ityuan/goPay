package routing

import (
	"crypto/rand"
	"errors"
	"math/big"
	"sort"
)

type Candidate struct {
	ChannelID     uint64 `json:"channel_id"`
	Weight        int    `json:"weight"`
	SortOrder     int    `json:"sort_order"`
	ConfigVersion uint64 `json:"config_version"`
	PluginCode    string `json:"plugin_code"`
	FeeBP         int    `json:"fee_bp"`
}

var ErrNoChannel = errors.New("no eligible channel")

// Ordered selects a single candidate without mutating the input.
// Round robin uses the last selected channel's ID, not a shifting array index.
func Ordered(strategy string, fixed, last uint64, candidates []Candidate) (Candidate, error) {
	if len(candidates) == 0 {
		return Candidate{}, ErrNoChannel
	}
	v := append([]Candidate(nil), candidates...)
	sort.Slice(v, func(i, j int) bool {
		if v[i].SortOrder != v[j].SortOrder {
			return v[i].SortOrder < v[j].SortOrder
		}
		return v[i].ChannelID < v[j].ChannelID
	})
	switch strategy {
	case "FIXED":
		for _, c := range v {
			if c.ChannelID == fixed {
				return c, nil
			}
		}
	case "ROUND_ROBIN":
		for i, c := range v {
			if c.ChannelID == last {
				return v[(i+1)%len(v)], nil
			}
		}
		return v[0], nil
	case "WEIGHTED_RANDOM":
		var total int64
		for _, c := range v {
			if c.Weight < 1 || c.Weight > 1000000 {
				return Candidate{}, errors.New("invalid weight")
			}
			total += int64(c.Weight)
		}
		n, e := rand.Int(rand.Reader, big.NewInt(total))
		if e != nil {
			return Candidate{}, e
		}
		pos := n.Int64()
		for _, c := range v {
			if pos < int64(c.Weight) {
				return c, nil
			}
			pos -= int64(c.Weight)
		}
	default:
		return Candidate{}, errors.New("unknown routing strategy")
	}
	return Candidate{}, ErrNoChannel
}
