package main

import (
	"math"
	"strings"
	"testing"
)

func paramCoord(t *testing.T, p obj) (Coord, string) {
	t.Helper()
	pd, ok := p["paramsData"].(obj)
	if !ok {
		t.Fatal("missing paramsData")
	}
	lon, ok1 := numberOf(pd["jd"])
	lat, ok2 := numberOf(pd["wd"])
	shift, _ := pd["dklb"].(string)
	if !ok1 || !ok2 {
		t.Fatal("missing coordinates")
	}
	return Coord{lon, lat}, shift
}

func paramShift(t *testing.T, p obj) string {
	t.Helper()
	pd, ok := p["paramsData"].(obj)
	if !ok {
		t.Fatal("missing paramsData")
	}
	shift, _ := pd["dklb"].(string)
	return shift
}

func TestGeometry(t *testing.T) {
	base := Coord{112.936833, 28.157238}
	target := Coord{112.927056, 28.175114}
	var pts [3]Coord
	var dists [3]float64
	for i, bearing := range []float64{0, 120, 240} {
		pts[i] = probePoint(base, 3000, bearing)
		dists[i] = geoDistance(pts[i], target)
	}
	got, e := solveTrilateration(pts, dists)
	if e != nil {
		t.Fatal(e)
	}
	if d := geoDistance(got, target); d > 2 {
		t.Fatalf("trilateration error %.3fm", d)
	}
	north := probePoint(base, 3000, 0)
	if north.Lat <= base.Lat || math.Abs(north.Lon-base.Lon) > 1e-9 {
		t.Fatalf("probe bearing 0 is not north: %#v", north)
	}
	near := scatterPoint(base, 50, 0.25, 0)
	if d := geoDistance(base, near); math.Abs(d-25) > 0.05 {
		t.Fatalf("scatter distance %.3fm", d)
	}
	for i := 0; i < 100; i++ {
		p := scatterPoint(base, 50, float64(i)/100, float64((i*37)%100)/100)
		if d := geoDistance(base, p); d > 50.000001 {
			t.Fatalf("scatter outside radius: %.3fm", d)
		}
	}
	// Three identical probes must be rejected instead of producing a point.
	if _, e := solveTrilateration([3]Coord{base, base, base}, [3]float64{1, 2, 3}); e == nil {
		t.Fatal("degenerate probes accepted")
	}
}

func TestBuildingCache(t *testing.T) {
	d := &Data{}
	c, ok := d.lookupBuilding("升华24栋")
	if !ok || math.Abs(c.Lon-112.93623687977747) > 1e-6 || math.Abs(c.Lat-28.158934833260243) > 1e-6 {
		t.Fatalf("seed lookup: %#v %v", c, ok)
	}
	if !cacheable("升华24栋") || cacheable("") || cacheable("你申报的租房地址") || cacheable(strings.Repeat("长", 13)) {
		t.Fatal("cacheable rules")
	}
	target := Coord{112.935978, 28.158930}
	d.learnBuilding("测试新栋", target)
	if got, ok := d.lookupBuilding("测试新栋"); !ok || got != target {
		t.Fatalf("learned lookup: %#v %v", got, ok)
	}
	d.learnBuilding("你申报的租房地址", target)
	if _, ok := d.lookupBuilding("你申报的租房地址"); ok {
		t.Fatal("private label was cached")
	}
}

func TestLocateAndCache(t *testing.T) {
	orig := api
	defer func() { api = orig }()
	t.Setenv("CSU_V3_JITTER_METERS", "0")
	target := Coord{112.935978, 28.158930}
	const name = "测试新栋"
	calls := 0
	done := false
	var submitted []obj
	api = func(a *Account, method string, p obj) (obj, error) {
		switch method {
		case "queryKqDkbc":
			return obj{"sfydk": done, "kdk": true, "dkbc": "测试班次", "lx": "0", "dkNonce": "nonce", "fwqsj": float64(1700000000000)}, nil
		case "jcqqwzsjsfndk":
			calls++
			pt, shift := paramCoord(t, p)
			if shift != "PA" {
				t.Fatalf("unexpected shift %s", shift)
			}
			dist := geoDistance(pt, target)
			return obj{"canDk": dist <= 300, "pcMi": math.Round(dist), "yxMc": name, "msg": ""}, nil
		case "xspadk":
			if p["dkNonce"] != "nonce" || p["dkbc"] != "测试班次" {
				t.Fatalf("bad submit: %#v", p)
			}
			if p["dksf"] != "湖南省" || p["dkcs"] != "长沙市" || p["dwly"] != "navigator" || p["wxCode"] != "" {
				t.Fatalf("bad protocol metadata: %#v", p)
			}
			submitted = append(submitted, p)
			done = true
			return obj{}, nil
		}
		t.Fatalf("unexpected API %s", method)
		return nil, nil
	}
	d := &Data{}
	a := &Account{Token: "demo", View: View{Kind: "PA"}}
	st, msg := d.run(a, true, func() error { return nil })
	if st != "done" || msg != labels["done"] {
		t.Fatalf("first run: %s %s", st, msg)
	}
	if a.Place != name || a.Location == nil || geoDistance(*a.Location, target) > 5 {
		t.Fatalf("located account: place=%q loc=%#v", a.Place, a.Location)
	}
	learned, ok := d.lookupBuilding(name)
	if !ok || geoDistance(learned, target) > 5 {
		t.Fatalf("learned cache: %#v %v", learned, ok)
	}
	if len(submitted) != 1 {
		t.Fatalf("submits=%d", len(submitted))
	}
	submittedPoint := Coord{submitted[0]["jd"].(float64), submitted[0]["wd"].(float64)}
	if geoDistance(submittedPoint, target) > 5 {
		t.Fatalf("submitted point far: %#v", submittedPoint)
	}

	// A second account should use base probe + learned-building verification,
	// without repeating the three-point solve.
	a2 := &Account{Token: "demo", View: View{Kind: "PA"}}
	calls, done, submitted = 0, false, nil
	st, msg = d.run(a2, true, func() error { return nil })
	if st != "done" {
		t.Fatalf("cache run: %s %s", st, msg)
	}
	if calls != 2 {
		t.Fatalf("cache hit should make base+verdict calls, got %d", calls)
	}
	if a2.Place != name || a2.Location == nil || geoDistance(*a2.Location, target) > 5 {
		t.Fatalf("cache account: place=%q loc=%#v", a2.Place, a2.Location)
	}
}

func TestStatusTypeDiscoveryAndFallback(t *testing.T) {
	orig := api
	defer func() { api = orig }()
	var calls []string
	api = func(a *Account, method string, p obj) (obj, error) {
		if method != "queryKqDkbc" {
			t.Fatalf("unexpected API %s", method)
		}
		shift := paramShift(t, p)
		calls = append(calls, shift)
		return obj{"sfydk": float64(0), "kdk": true, "dkbc": "留校班次", "lx": "2", "dkNonce": "n", "fwqsj": float64(1700000000000)}, nil
	}
	a := &Account{Token: "demo", View: View{Kind: "PA"}}
	st, _, e := status(a)
	if e != nil || st != "ready" || a.LX != "2" || a.Kind != "LX" {
		t.Fatalf("type discovery: st=%s lx=%q kind=%q err=%v", st, a.LX, a.Kind, e)
	}
	if strings.Join(calls, ",") != "PA,LX" {
		t.Fatalf("type discovery calls=%v", calls)
	}

	// When one shift returns a business error, the alternate shift is tried.
	calls = nil
	api = func(a *Account, method string, p obj) (obj, error) {
		shift := paramShift(t, p)
		calls = append(calls, shift)
		if shift == "PA" {
			return nil, network
		}
		return obj{"sfydk": false, "kdk": true, "dkbc": "留校班次", "lx": float64(2), "dkNonce": "n"}, nil
	}
	b := &Account{Token: "demo", View: View{Kind: "PA"}}
	st, _, e = status(b)
	if e != nil || st != "ready" || b.LX != "2" || b.Kind != "LX" {
		t.Fatalf("fallback: st=%s lx=%q kind=%q err=%v", st, b.LX, b.Kind, e)
	}
	if strings.Join(calls, ",") != "PA,LX" {
		t.Fatalf("fallback calls=%v", calls)
	}
}

func TestOtherType(t *testing.T) {
	origAPI, origRandom := api, randomPair
	defer func() { api = origAPI; randomPair = origRandom }()
	t.Setenv("CSU_V3_JITTER_METERS", "50")
	randomPair = func() (float64, float64) { return 0.25, 0 }
	day := today()
	first := day[:7] + "-01"
	base, e := basePoint()
	if e != nil {
		t.Fatal(e)
	}
	done, history, locationCalls := false, true, 0
	var submitted obj
	api = func(a *Account, method string, p obj) (obj, error) {
		switch method {
		case "queryKqDkbc":
			shift := paramShift(t, p)
			if shift != "PA" {
				t.Fatalf("lx=3 should use PA status shift, got %s", shift)
			}
			return obj{"sfydk": done, "kdk": true, "dkbc": "其他班次", "lx": "3", "dkNonce": "nonce3", "fwqsj": float64(1700000000000)}, nil
		case "jcqqwzsjsfndk":
			locationCalls++
			t.Fatal("lx=3 must not call location check")
			return nil, nil
		case "queryPadkKqAyListByXh":
			pd := p["paramsData"].(obj)
			if pd["dklb"] != "PA" || pd["rq"] != day {
				t.Fatalf("bad history query: %#v", p)
			}
			if !history {
				return nil, network
			}
			return obj{"bykq": []any{
				obj{"rq": first, "dz": "旧地点"},
				obj{"rq": day, "dz": "后湖小区-南区"},
				obj{"rq": "2099-01-01", "dz": "未来地点"},
			}}, nil
		case "xspadk":
			submitted = p
			done = true
			return obj{}, nil
		}
		t.Fatalf("unexpected API %s", method)
		return nil, nil
	}
	d := &Data{}
	a := &Account{Token: "demo", View: View{Kind: "PA"}}
	st, msg := d.run(a, true, func() error { return nil })
	if st != "done" || msg != labels["done"] {
		t.Fatalf("other type run: %s %s", st, msg)
	}
	if locationCalls != 0 {
		t.Fatal("lx=3 called location check")
	}
	if a.Place != "" || a.Location == nil || *a.Location != base {
		t.Fatalf("other type location: place=%q loc=%#v base=%#v", a.Place, a.Location, base)
	}
	if submitted["dkdz"] != "后湖小区-南区" {
		t.Fatalf("other type place: %#v", submitted["dkdz"])
	}
	point := Coord{submitted["jd"].(float64), submitted["wd"].(float64)}
	if d := geoDistance(point, base); math.Abs(d-25) > 0.1 {
		t.Fatalf("other type scatter distance %.3f", d)
	}

	// No recent history: use the default place name, still with no location check.
	a2 := &Account{Token: "demo", View: View{Kind: "PA"}}
	done, history, submitted = false, false, nil
	st, msg = d.run(a2, true, func() error { return nil })
	if st != "done" || submitted == nil || submitted["dkdz"] != "中南大学" {
		t.Fatalf("other type default: st=%s msg=%s payload=%#v", st, msg, submitted)
	}
}

func TestJitterValidationAndFallback(t *testing.T) {
	origAPI, origRandom := api, randomPair
	defer func() { api = origAPI; randomPair = origRandom }()
	t.Setenv("CSU_V3_JITTER_METERS", "50")
	randomPair = func() (float64, float64) { return 0.25, 0 }
	origin := Coord{10, 20}
	for _, accept := range []bool{true, false} {
		done := false
		var submitted obj
		api = func(a *Account, method string, p obj) (obj, error) {
			switch method {
			case "queryKqDkbc":
				return obj{"sfydk": done, "kdk": true, "dkbc": "test", "lx": "0", "dkNonce": "n", "fwqsj": float64(1700000000000)}, nil
			case "jcqqwzsjsfndk":
				pt, _ := paramCoord(t, p)
				dist := geoDistance(pt, origin)
				can := dist < 0.5 || accept
				return obj{"canDk": can, "yxMc": "模拟楼栋", "pcMi": math.Round(dist)}, nil
			case "xspadk":
				submitted = p
				done = true
				return obj{}, nil
			}
			t.Fatalf("unexpected API %s", method)
			return nil, nil
		}
		d := &Data{}
		a := &Account{Token: "demo", View: View{Kind: "PA"}, Location: &Coord{Lon: 10, Lat: 20}}
		st, msg := d.run(a, true, func() error { return nil })
		if st != "done" || submitted == nil {
			t.Fatalf("accept=%v: %s %s", accept, st, msg)
		}
		point := Coord{submitted["jd"].(float64), submitted["wd"].(float64)}
		got := geoDistance(point, origin)
		if accept && math.Abs(got-25) > 0.1 {
			t.Fatalf("jitter not used: %.3fm", got)
		}
		if !accept && got > 0.001 {
			t.Fatalf("jitter fallback not exact: %.6fm", got)
		}
	}
}

func TestBaseAcceptedWithoutDistance(t *testing.T) {
	orig := api
	defer func() { api = orig }()
	t.Setenv("CSU_V3_JITTER_METERS", "0")
	base, e := basePoint()
	if e != nil {
		t.Fatal(e)
	}
	done := false
	var submitted obj
	api = func(a *Account, method string, p obj) (obj, error) {
		switch method {
		case "queryKqDkbc":
			return obj{"sfydk": done, "kdk": true, "dkbc": "test", "lx": "0", "dkNonce": "n", "fwqsj": float64(1700000000000)}, nil
		case "jcqqwzsjsfndk":
			return obj{"canDk": true, "yxMc": "基准点"}, nil
		case "xspadk":
			submitted = p
			done = true
			return obj{}, nil
		}
		t.Fatalf("unexpected API %s", method)
		return nil, nil
	}
	d := &Data{}
	a := &Account{Token: "demo", View: View{Kind: "PA"}}
	st, msg := d.run(a, true, func() error { return nil })
	if st != "done" {
		t.Fatalf("base accepted run: %s %s", st, msg)
	}
	if a.Place != "基准点" || a.Location != nil {
		t.Fatalf("base accepted should not save coordinates: place=%q loc=%#v", a.Place, a.Location)
	}
	point := Coord{submitted["jd"].(float64), submitted["wd"].(float64)}
	if geoDistance(point, base) > 0.001 {
		t.Fatalf("base accepted submitted elsewhere: %#v", point)
	}
	if _, ok := d.lookupBuilding("基准点"); ok {
		t.Fatal("base accepted point was cached")
	}
}

func TestLocationDataRoundTrip(t *testing.T) {
	home = t.TempDir()
	d, e := load()
	if e != nil {
		t.Fatal(e)
	}
	d.Accounts = []Account{{
		View:     View{ID: "a", Mask: "尾号 1234", Kind: "LX", LX: "2", Place: "模拟楼栋", State: "ready"},
		User:     "10001",
		Pass:     "fixture",
		Location: &Coord{Lon: 112.9, Lat: 28.1},
	}}
	d.Learned = map[string]Coord{"测试新栋": {Lon: 112.935978, Lat: 28.159}}
	if e := d.save(); e != nil {
		t.Fatal(e)
	}
	q, e := load()
	if e != nil {
		t.Fatal(e)
	}
	if len(q.Accounts) != 1 {
		t.Fatal("account lost")
	}
	a := q.Accounts[0]
	if a.LX != "2" || a.Kind != "LX" || a.Place != "模拟楼栋" || a.Location == nil || *a.Location != (Coord{Lon: 112.9, Lat: 28.1}) {
		t.Fatalf("account roundtrip: %#v", a)
	}
	if got, ok := q.lookupBuilding("测试新栋"); !ok || got != d.Learned["测试新栋"] {
		t.Fatalf("learned roundtrip: %#v %v", got, ok)
	}
}
