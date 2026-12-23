package tracking

import (
	_ "embed"
	"strconv"
	"strings"
	"sync"
)

// Airport points from the public-domain OurAirports airports.csv snapshot on 2026-12-20.
// https://ourairports.com/data/
// Source SHA-256 07d1a9e45e4fc9c27e86aff807b5f24df23024286cd45e77d991995e2d46f45f.
// Includes 4,080 schedules-capable or existing Tracking airports (93,015 bytes). Only an
// IATA code unique across the entire source snapshot, including closed airports, is accepted.
//
//go:embed map_airports.tsv
var mapAirports string

var airportMapPoints = sync.OnceValue(func() map[string]MapCoordinate {
	out := make(map[string]MapCoordinate)
	for line := range strings.Lines(mapAirports) {
		if len(line) < 5 {
			continue
		}
		latText, lonText, ok := strings.Cut(strings.TrimSpace(line[4:]), "\t")
		if !ok {
			continue
		}
		lat, latErr := strconv.ParseFloat(latText, 64)
		lon, lonErr := strconv.ParseFloat(lonText, 64)
		point := MapCoordinate{Lat: lat, Lon: lon}
		if latErr == nil && lonErr == nil && point.Valid() {
			out[line[:3]] = point
		}
	}
	return out
})

// AirportMapPoint resolves an IATA airport code to its public coordinates without a network call.
func AirportMapPoint(code string) (MapCoordinate, bool) {
	if len(code) != 3 {
		return MapCoordinate{}, false
	}
	point, ok := airportMapPoints()[strings.ToUpper(code)]
	return point, ok
}
