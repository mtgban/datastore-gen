package main

import (
	"log"
	"strings"

	"github.com/mtgban/datastore-gen/internal/emit"
	"github.com/mtgban/go-tcgplayer"
)

// codeByDexSet is the set code of the group each tcgdex set was joined by.
// groups are in group-id order, so where two joined one set the older holds it.
func codeByDexSet(groups []tcgplayer.Group, joined map[int]*tcgdexSet, codes map[int]string) map[string]string {
	out := map[string]string{}
	for _, group := range groups {
		dex := joined[group.GroupID]
		if dex == nil {
			continue
		}
		if _, taken := out[dex.ID]; !taken {
			out[dex.ID] = codes[group.GroupID]
		}
	}
	return out
}

// dexSetCode claims a code for a tcgdex set no group joined: its own id, or
// a marked one where that is taken or spells no code at all.
func dexSetCode(id string, used map[string]bool) string {
	code := emit.SetCodeOf(id)
	if code == "" || used[code] {
		code = emit.FreeSetCode(used, strings.TrimPrefix(code+"-DEX", "-"))
		log.Printf("tcgdex set %q: no code of its own is free, minted under %s", id, code)
	}
	used[code] = true
	return code
}
