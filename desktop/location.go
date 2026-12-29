package main

import (
	crand "crypto/rand"
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Coord is a longitude/latitude pair in degrees (longitude first).
type Coord struct {
	Lon float64
	Lat float64
}

//go:embed buildings.json
var buildingSeedJSON []byte

type buildingSeedFile struct {
	Base   [2]float64            `json:"base"`
	Points map[string][2]float64 `json:"points"`
}

var (
	seedOnce sync.Once
	seedData buildingSeedFile
	seedErr  error
)

const earthRadius = 6371000.0
const degree = math.Pi / 180

func loadBuildingSeed() (buildingSeedFile, error) {
	seedOnce.Do(func() { seedErr = json.Unmarshal(buildingSeedJSON, &seedData) })
	return seedData, seedErr
}
func validCoord(p Coord) bool {
	return !math.IsNaN(p.Lon) && !math.IsNaN(p.Lat) && !math.IsInf(p.Lon, 0) && !math.IsInf(p.Lat, 0) &&
		math.Abs(p.Lon) <= 180 && math.Abs(p.Lat) <= 90
}
func trimName(s string) string { return strings.TrimSpace(s) }
func cleanText(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return ' '
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}

// cacheable mirrors the router's rule: non-empty, at most 12 characters, and
// not one of the generic/private address labels.
func cacheable(name string) bool {
	name = trimName(name)
	n := utf8.RuneCountInString(name)
	return n > 0 && n <= 12 && !strings.Contains(name, "租房") && !strings.Contains(name, "申报") && !strings.Contains(name, "地址")
}

func (d *Data) lookupBuilding(name string) (Coord, bool) {
	name = trimName(name)
	if name == "" {
		return Coord{}, false
	}
	if d != nil {
		if p, ok := d.Learned[name]; ok && validCoord(p) {
			return p, true
		}
	}
	seed, e := loadBuildingSeed()
	if e != nil {
		return Coord{}, false
	}
	p, ok := seed.Points[name]
	if !ok || !validCoord(Coord{p[0], p[1]}) {
		return Coord{}, false
	}
	return Coord{p[0], p[1]}, true
}

func (d *Data) learnBuilding(name string, p Coord) {
	name = trimName(name)
	if d == nil || !validCoord(p) || !cacheable(name) {
		return
	}
	if d.Learned == nil {
		d.Learned = map[string]Coord{}
	}
	d.Learned[name] = p
}

func basePoint() (Coord, error) {
	seed, e := loadBuildingSeed()
	if e != nil {
		return Coord{}, e
	}
	p := Coord{seed.Base[0], seed.Base[1]}
	if !validCoord(p) {
		return Coord{}, errors.New("invalid seed base")
	}
	return p, nil
}

func (d *Data) cachedPoint(a *Account) (Coord, bool) {
	if cacheable(a.Place) {
		if p, ok := d.lookupBuilding(a.Place); ok {
			return p, true
		}
	}
	if a.Location != nil && validCoord(*a.Location) {
		return *a.Location, true
	}
	return Coord{}, false
}

func (d *Data) saveLocation(a *Account, name string, p Coord, saveCoord bool) {
	name = trimName(name)
	if name != "" && name != a.Place {
		a.Place = name
	}
	if saveCoord && validCoord(p) {
		q := p
		a.Location = &q
	}
}

// ---- Geometry (same spherical model and constants as csu_dk / router geo.sh) ----

func shiftPoint(p Coord, east, north float64) Coord {
	return Coord{
		Lon: p.Lon + east/(earthRadius*degree*math.Cos(p.Lat*degree)),
		Lat: p.Lat + north/(earthRadius*degree),
	}
}

func probePoint(p Coord, radius, bearing float64) Coord {
	a := bearing * degree
	return shiftPoint(p, radius*math.Sin(a), radius*math.Cos(a))
}

func scatterPoint(p Coord, radius, u, v float64) Coord {
	if radius <= 0 {
		return p
	}
	if u < 0 {
		u = 0
	}
	if u >= 1 {
		u = 0.9999999999
	}
	if v < 0 {
		v = 0
	}
	if v >= 1 {
		v = 0.9999999999
	}
	dist := radius * math.Sqrt(u)
	bearing := 2 * math.Pi * v
	return shiftPoint(p, dist*math.Sin(bearing), dist*math.Cos(bearing))
}

func geoDistance(a, b Coord) float64 {
	lat1, lat2 := a.Lat*degree, b.Lat*degree
	h := math.Sin((lat2-lat1)/2)*math.Sin((lat2-lat1)/2) +
		math.Cos(lat1)*math.Cos(lat2)*math.Sin((b.Lon-a.Lon)*degree/2)*math.Sin((b.Lon-a.Lon)*degree/2)
	if h > 1 {
		h = 1
	}
	if h < 0 {
		h = 0
	}
	return 2 * earthRadius * math.Atan2(math.Sqrt(h), math.Sqrt(1-h))
}

type vec3 [3]float64

func dot3(a, b vec3) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
func cross3(a, b vec3) vec3 {
	return vec3{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}
func ecef(p Coord) vec3 {
	lat, lon := p.Lat*degree, p.Lon*degree
	return vec3{
		earthRadius * math.Cos(lat) * math.Cos(lon),
		earthRadius * math.Cos(lat) * math.Sin(lon),
		earthRadius * math.Sin(lat),
	}
}
func fromECEF(v vec3) Coord {
	return Coord{
		Lon: math.Atan2(v[1], v[0]) / degree,
		Lat: math.Atan2(v[2], math.Hypot(v[0], v[1])) / degree,
	}
}

func solveTrilateration(points [3]Coord, dists [3]float64) (Coord, error) {
	p0, p1, p2 := ecef(points[0]), ecef(points[1]), ecef(points[2])
	chord := [3]float64{}
	for i := 0; i < 3; i++ {
		chord[i] = 2 * earthRadius * math.Sin(dists[i]/(2*earthRadius))
	}
	n1 := vec3{2 * (p1[0] - p0[0]), 2 * (p1[1] - p0[1]), 2 * (p1[2] - p0[2])}
	n2 := vec3{2 * (p2[0] - p0[0]), 2 * (p2[1] - p0[1]), 2 * (p2[2] - p0[2])}
	k1 := dot3(p1, p1) - dot3(p0, p0) + chord[0]*chord[0] - chord[1]*chord[1]
	k2 := dot3(p2, p2) - dot3(p0, p0) + chord[0]*chord[0] - chord[2]*chord[2]
	a11, a22, n1n2 := dot3(n1, n1), dot3(n2, n2), dot3(n1, n2)
	det := a11*a22 - n1n2*n1n2
	if det <= 1e-6*a11*a22 {
		return Coord{}, errors.New("degenerate probes")
	}
	along := cross3(n1, n2)
	ca := (k1*a22 - k2*n1n2) / det
	cb := (k2*a11 - k1*n1n2) / det
	anchor := vec3{ca*n1[0] + cb*n2[0], ca*n1[1] + cb*n2[1], ca*n1[2] + cb*n2[2]}
	qa := dot3(along, along)
	if qa == 0 {
		return Coord{}, errors.New("degenerate probes")
	}
	qb := 2 * dot3(anchor, along)
	qc := dot3(anchor, anchor) - earthRadius*earthRadius
	disc := qb*qb - 4*qa*qc
	roots := []float64{}
	if disc <= 0 {
		roots = append(roots, -qb/(2*qa))
	} else {
		sr := math.Sqrt(disc)
		roots = append(roots, (-qb+sr)/(2*qa), (-qb-sr)/(2*qa))
	}
	bestErr := math.Inf(1)
	var best Coord
	for _, t := range roots {
		cand := fromECEF(vec3{anchor[0] + t*along[0], anchor[1] + t*along[1], anchor[2] + t*along[2]})
		err := 0.0
		for i := 0; i < 3; i++ {
			d := math.Abs(geoDistance(cand, points[i]) - dists[i])
			if d > err {
				err = d
			}
		}
		if err < bestErr {
			bestErr, best = err, cand
		}
	}
	if math.IsInf(bestErr, 1) {
		return Coord{}, errors.New("no solution")
	}
	return best, nil
}

// ---- Location API ----

type locVerdict struct {
	ok, hasPC bool
	pc        float64
	name      string
	reason    string
}

func numberOf(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, e := n.Float64()
		return f, e == nil
	case string:
		f, e := strconv.ParseFloat(strings.TrimSpace(n), 64)
		return f, e == nil
	}
	return 0, false
}
func locationVerdict(a *Account, shift string, p Coord) (locVerdict, error) {
	d, e := api(a, "jcqqwzsjsfndk", obj{"paramsData": obj{"jd": p.Lon, "wd": p.Lat, "dklb": shift}})
	if e != nil {
		return locVerdict{}, e
	}
	v := locVerdict{ok: yes(d["canDk"])}
	if s, ok := d["yxMc"].(string); ok {
		v.name = cleanText(s)
	}
	if pc, ok := numberOf(d["pcMi"]); ok && pc >= 0 {
		v.pc, v.hasPC = pc, true
	}
	for _, k := range []string{"msg", "reason"} {
		if s, ok := d[k].(string); ok && v.reason == "" {
			v.reason = cleanText(s)
		}
	}
	return v, nil
}

func locateAround(a *Account, shift string, start Coord) (Coord, locVerdict, error) {
	current, radius := start, 3000.0
	for attempt := 1; attempt <= 3; attempt++ {
		var pts [3]Coord
		var dists [3]float64
		for i, bearing := range []float64{0, 120, 240} {
			p := probePoint(current, radius, bearing)
			v, e := locationVerdict(a, shift, p)
			if e != nil {
				return Coord{}, locVerdict{}, e
			}
			if !v.hasPC {
				return Coord{}, locVerdict{}, fmt.Errorf("%w：学校接口没有返回定位距离，请稍后重试", network)
			}
			pts[i], dists[i] = p, v.pc
		}
		guess, e := solveTrilateration(pts, dists)
		if e != nil {
			return Coord{}, locVerdict{}, errors.New("三个探点重合了，无法测定坐标")
		}
		v, e := locationVerdict(a, shift, guess)
		if e != nil {
			return Coord{}, locVerdict{}, e
		}
		if !v.hasPC {
			return Coord{}, locVerdict{}, fmt.Errorf("%w：学校接口没有返回定位距离，请稍后重试", network)
		}
		if v.pc <= 50 {
			return guess, v, nil
		}
		current = guess
		minD := dists[0]
		if dists[1] < minD {
			minD = dists[1]
		}
		if dists[2] < minD {
			minD = dists[2]
		}
		radius = math.Max(3000, 0.05*minD)
	}
	return Coord{}, locVerdict{}, errors.New("没能测定这个地址的位置，请稍后重试")
}

func samePoint(a, b Coord) bool { return a == b }

func (d *Data) resolveForSubmit(a *Account, shift string) (Coord, string, error) {
	var last locVerdict
	tried := Coord{}
	hasTried := false
	if cached, ok := d.cachedPoint(a); ok {
		tried, hasTried = cached, true
		v, e := locationVerdict(a, shift, cached)
		if e != nil {
			return Coord{}, "", e
		}
		last = v
		if v.ok {
			d.saveLocation(a, v.name, cached, true)
			name := v.name
			if name == "" {
				name = a.Place
			}
			return cached, name, nil
		}
	}
	base, e := basePoint()
	if e != nil {
		return Coord{}, "", errors.New("楼栋种子文件缺失或损坏")
	}
	if !hasTried || !samePoint(tried, base) {
		v, e := locationVerdict(a, shift, base)
		if e != nil {
			return Coord{}, "", e
		}
		last = v
	}
	if last.ok && !last.hasPC {
		d.saveLocation(a, last.name, base, false)
		name := last.name
		if name == "" {
			name = a.Place
		}
		return base, name, nil
	}
	building := last.name
	if building != "" && building != a.Place && cacheable(building) {
		if candidate, ok := d.lookupBuilding(building); ok &&
			(!hasTried || !samePoint(tried, candidate)) && !samePoint(base, candidate) {
			v, e := locationVerdict(a, shift, candidate)
			if e != nil {
				return Coord{}, "", e
			}
			last = v
			if v.ok {
				d.saveLocation(a, v.name, candidate, true)
				name := v.name
				if name == "" {
					name = a.Place
				}
				return candidate, name, nil
			}
		}
	}
	coord, finalV, e := locateAround(a, shift, base)
	if e != nil {
		return Coord{}, "", e
	}
	if !finalV.ok {
		reason, name, pc := finalV.reason, finalV.name, "?"
		if reason == "" {
			reason = "—"
		}
		if name == "" {
			name = "?"
		}
		if finalV.hasPC {
			pc = strconv.FormatFloat(finalV.pc, 'f', -1, 64)
		}
		msg := fmt.Sprintf("位置校验未通过：%s（距 %s %s 米）", reason, name, pc)
		if a.LX == "2" {
			msg += "；留校学生外出时请在学校 App 申请外出打卡"
		}
		return Coord{}, "", errors.New(msg)
	}
	name := finalV.name
	if name == "" {
		name = building
	}
	d.saveLocation(a, name, coord, true)
	if name != "" {
		d.learnBuilding(name, coord)
	}
	if name == "" {
		name = a.Place
	}
	return coord, name, nil
}

// ---- Jitter and other (lx=3) path ----

func jitterRadius() int {
	radius := 50
	if s := strings.TrimSpace(os.Getenv("CSU_V3_JITTER_METERS")); s != "" {
		if n, e := strconv.Atoi(s); e == nil {
			radius = n
		}
	}
	if radius < 0 {
		radius = 50
	}
	if radius > 300 {
		radius = 300
	}
	return radius
}

func securePair() (float64, float64) {
	var b [16]byte
	if _, e := crand.Read(b[:]); e != nil {
		return 0, 0
	}
	return float64(binary.LittleEndian.Uint64(b[:8])) / 18446744073709551616.0,
		float64(binary.LittleEndian.Uint64(b[8:])) / 18446744073709551616.0
}

var randomPair = securePair

func (d *Data) jitter(a *Account, shift string, p Coord) (Coord, string, error) {
	radius := jitterRadius()
	if radius <= 0 {
		return p, "", nil
	}
	for i := 0; i < 2; i++ {
		u, v := randomPair()
		q := scatterPoint(p, float64(radius), u, v)
		vd, e := locationVerdict(a, shift, q)
		if e != nil {
			if errors.Is(e, auth) {
				return Coord{}, "", e
			}
			continue
		}
		if vd.ok {
			return q, vd.name, nil
		}
	}
	return p, "", nil
}

func (d *Data) recentDZ(a *Account) string {
	day := today()
	dta, e := api(a, "queryPadkKqAyListByXh", obj{"paramsData": obj{"rq": day, "dklb": "PA"}})
	if e != nil {
		return ""
	}
	rows, ok := dta["bykq"].([]any)
	if !ok {
		return ""
	}
	first := day[:7] + "-01"
	bestDate, bestName := "", ""
	for _, row := range rows {
		m, ok := row.(map[string]any)
		if !ok {
			continue
		}
		name, _ := m["dz"].(string)
		date, _ := m["rq"].(string)
		if name == "" || date < first || date > day {
			continue
		}
		if date > bestDate {
			bestDate, bestName = date, name
		}
	}
	return bestName
}

func submitPayload(p Coord, id, name, nonce string, fw int64) obj {
	dwsj := fw
	if dwsj <= 0 {
		dwsj = time.Now().UnixMilli()
	}
	return obj{
		"jd": p.Lon, "wd": p.Lat, "dkbc": id, "dkdz": name,
		"dksf": "湖南省", "dkcs": "长沙市", "dkNonce": nonce,
		"accuracy": 10, "dwsj": dwsj, "dwly": "navigator", "wxCode": "",
	}
}

func locationRunError(e error) (string, string) {
	if errors.Is(e, auth) {
		return "auth", e.Error()
	}
	if errors.Is(e, network) {
		return "network", "位置校验请求失败，未提交"
	}
	return "location", e.Error()
}

func (d *Data) runNormal(a *Account, id, nonce string, fw int64, shift string, save func() error) (string, string) {
	coord, name, e := d.resolveForSubmit(a, shift)
	if e != nil {
		return locationRunError(e)
	}
	jp, jname, e := d.jitter(a, shift, coord)
	if e != nil {
		return locationRunError(e)
	}
	if strings.TrimSpace(jname) != "" {
		name = jname
	}
	a.Sent = today()
	if save() != nil {
		a.Sent = ""
		return "error", "无法记录提交状态，已停止"
	}
	api(a, "xspadk", submitPayload(jp, id, name, nonce, fw))
	st, _, _, _, _, e := statusTicket(a)
	if e == nil && (st == "done" || st == "free") {
		return st, labels[st]
	}
	return "pending", labels["pending"]
}

func (d *Data) runOther(a *Account, id, nonce string, fw int64, save func() error) (string, string) {
	coord, ok := d.cachedPoint(a)
	if !ok {
		base, e := basePoint()
		if e != nil {
			return "location", "楼栋种子文件缺失或损坏"
		}
		coord = base
		d.saveLocation(a, "", base, true)
	}
	submitPoint := coord
	if radius := jitterRadius(); radius > 0 {
		u, v := randomPair()
		submitPoint = scatterPoint(coord, float64(radius), u, v)
	}
	name := d.recentDZ(a)
	if name == "" {
		name = "中南大学"
	}
	a.Sent = today()
	if save() != nil {
		a.Sent = ""
		return "error", "无法记录提交状态，已停止"
	}
	api(a, "xspadk", submitPayload(submitPoint, id, name, nonce, fw))
	st, _, _, _, _, e := statusTicket(a)
	if e == nil && (st == "done" || st == "free") {
		return st, labels[st]
	}
	return "pending", labels["pending"]
}

func (d *Data) run(a *Account, submit bool, save func() error) (string, string) {
	st, id, nonce, fw, shift, e := statusTicket(a)
	if e == auth && !a.Block {
		e = a.login("", false)
		if e == nil {
			st, id, nonce, fw, shift, e = statusTicket(a)
		}
	}
	if e != nil {
		if loginFailure(e) {
			a.Block = true
			return "auth", e.Error()
		}
		return "network", e.Error()
	}
	if st == "done" || st == "free" {
		return st, labels[st]
	}
	if a.Sent == today() {
		return "pending", labels["pending"]
	}
	if !submit || st != "ready" {
		return st, labels[st]
	}
	if a.LX == "3" {
		return d.runOther(a, id, nonce, fw, save)
	}
	return d.runNormal(a, id, nonce, fw, shift, save)
}

// package-level wrapper kept for tests and callers that do not need shared
// learned building state.
func run(a *Account, submit bool, save func() error) (string, string) {
	return (&Data{}).run(a, submit, save)
}
