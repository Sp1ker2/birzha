package robots

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"strings"

	"birzha/exchange/internal/market"
)

// The exchange used to speak Russian, and browsers still keep such names.
var (
	oldRoles   = []string{"Маклер ", "Меняла ", "Толпа ", "Базар ", "Догоняла ", "Знайка "} // in the order of team
	oldMarkets = map[string]string{"SMVR": "Самовар"}
	oldNames   = []string{"Осторожный", "Быстрый", "Хитрый", "Спокойный", "Упрямый", "Весёлый", "Мудрый", "Смелый"}
	newNames   = []string{"Обережний", "Швидкий", "Хитрий", "Спокійний", "Упертий", "Веселий", "Мудрий", "Сміливий"}
	oldBeasts  = []string{"барсук", "филин", "хомяк", "бобр", "лис", "енот", "кит", "зубр"}
	newBeasts  = []string{"борсук", "пугач", "хом’як", "бобер", "лис", "єнот", "кит", "зубр"}
)

// key finds the account of a robot in the exchange, which keeps only its hash.
func key(name string) string { return "robot: " + name }

func hashed(key string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(key))) }

// Renamed gives a saved exchange with the names of today, so that the robots
// find their accounts and orders. Names that people chose stay.
func Renamed(state []byte) []byte {
	if !bytes.Contains(state, []byte(hashed(key(oldRoles[1]+oldMarkets["SMVR"])))) {
		return state
	}
	var pairs []string
	for _, l := range market.Listings {
		was := oldMarkets[l.Symbol]
		if was == "" {
			was = l.Name
		}
		for i, r := range team(l) {
			old := oldRoles[i] + was
			pairs = append(pairs, `"`+old+`"`, `"`+r.name+`"`, hashed(key(old)), hashed(key(r.name)))
		}
	}
	for i, name := range oldNames {
		for k, beast := range oldBeasts {
			pairs = append(pairs, `"`+name+" "+beast+`"`, `"`+newNames[i]+" "+newBeasts[k]+`"`)
		}
	}
	return []byte(strings.NewReplacer(pairs...).Replace(string(state)))
}
