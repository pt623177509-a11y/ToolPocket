package toolbox

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"strings"
	"sync"
	"time"
)

// regions.json is derived from the public dataset
// modood/Administrative-divisions-of-China (pca-code.json): three levels
// (province -> city -> district) with the six-digit district codes used as the
// first six digits of resident ID numbers. Municipalities have one city entry
// named after the province, and directly administered-town cities are collapsed
// into one district with code <city>00.
//
//go:embed regions.json
var regionsJSON []byte

// District is one county-level division with its six-digit administrative code.
type District struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// City is one prefecture-level division.
type City struct {
	Name      string     `json:"name"`
	Districts []District `json:"districts"`
}

// Province is one province-level division.
type Province struct {
	Name   string `json:"name"`
	Cities []City `json:"cities"`
}

var (
	regionsOnce sync.Once
	regionsData []Province
)

func loadRegions() []Province {
	regionsOnce.Do(func() {
		if err := json.Unmarshal(regionsJSON, &regionsData); err != nil {
			panic("toolbox: invalid regions.json: " + err.Error())
		}
	})
	return regionsData
}

var idWeights = [17]int{7, 9, 10, 5, 8, 4, 2, 1, 6, 3, 7, 9, 10, 5, 8, 4, 2}

const idCheckChars = "10X98765432"

// idCheckDigit computes the 18th (check) digit of the first 17 ID digits.
func idCheckDigit(first17 string) byte {
	sum := 0
	for i := 0; i < 17; i++ {
		sum += int(first17[i]-'0') * idWeights[i]
	}
	return idCheckChars[sum%11]
}

// validID checks the format and the check digit of an 18-digit resident ID.
func validID(id string) bool {
	if len(id) != 18 {
		return false
	}
	for i := 0; i < 17; i++ {
		if id[i] < '0' || id[i] > '9' {
			return false
		}
	}
	return id[17] == idCheckDigit(id[:17])
}

// generateIDs creates count unique 18-digit resident IDs for the region code,
// birth date and gender. Sequences are drawn without replacement from the 500
// possibilities for each gender.
func generateIDs(regionCode string, birth time.Time, male bool, count int) []string {
	if count < 1 {
		count = 1
	}
	if count > 500 {
		count = 500
	}
	now := time.Now().UnixNano()
	rng := rand.New(rand.NewPCG(uint64(now), uint64(now>>32)^0x9e3779b97f4a7c15))
	order := rng.Perm(500)
	date := birth.Format("20060102")
	ids := make([]string, 0, count)
	for i := 0; i < count; i++ {
		n := order[i]
		seq := n * 2
		if male {
			seq++
		}
		first17 := regionCode + date + fmt.Sprintf("%03d", seq)
		ids = append(ids, first17+string(idCheckDigit(first17)))
	}
	return ids
}

// currentRegionCode returns the six-digit code of the selected district.
func (m *Model) currentRegionCode() string {
	if m.provinceIdx < 0 || m.provinceIdx >= len(m.regions) {
		return ""
	}
	prov := m.regions[m.provinceIdx]
	if m.cityIdx < 0 || m.cityIdx >= len(prov.Cities) {
		return ""
	}
	city := prov.Cities[m.cityIdx]
	if m.districtIdx < 0 || m.districtIdx >= len(city.Districts) {
		return ""
	}
	return city.Districts[m.districtIdx].Code
}

func (m *Model) regionLabel() string {
	if m.provinceIdx < 0 || m.provinceIdx >= len(m.regions) {
		return ""
	}
	prov := m.regions[m.provinceIdx]
	names := []string{prov.Name}
	if m.cityIdx >= 0 && m.cityIdx < len(prov.Cities) {
		city := prov.Cities[m.cityIdx]
		if city.Name != prov.Name {
			names = append(names, city.Name)
		}
		if m.districtIdx >= 0 && m.districtIdx < len(city.Districts) {
			names = append(names, city.Districts[m.districtIdx].Name)
		}
	}
	return strings.Join(names, " / ")
}
