package geom

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/shared"
)

// game-rules §3、§5：三角表與路徑檔提交進版控後內容固定；改動必須連同 rules_version 一起改。
func TestTablesHash(t *testing.T) {
	t.Parallel()
	trig := sha256.New()
	var b [4]byte
	for _, tbl := range [][rules.AngleUnits]int32{CosQ14, SinQ14} {
		for _, v := range tbl {
			binary.LittleEndian.PutUint32(b[:], uint32(v))
			trig.Write(b[:])
		}
	}
	trigJSON, err := os.ReadFile("../../../shared/trig.json")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{
		"trig_table.go 數值":  hex.EncodeToString(trig.Sum(nil)),
		"shared/paths.json": sum(shared.PathsJSON),
		"shared/trig.json":  sum(trigJSON),
	}
	for name, h := range got {
		if want := tableHashes[name]; h != want {
			t.Errorf("%s 的 SHA-256 = %s, want %s（表格改了就要加 rules_version 並重產黃金重播）", name, h, want)
		}
	}
}

func sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func TestTrigSanity(t *testing.T) {
	t.Parallel()
	cases := []struct {
		a        uint32
		cos, sin int32
	}{{0, 16384, 0}, {1024, 0, 16384}, {2048, -16384, 0}, {3072, 0, -16384}}
	for _, c := range cases {
		if CosQ14[c.a] != c.cos || SinQ14[c.a] != c.sin {
			t.Errorf("角度 %d：cos=%d sin=%d", c.a, CosQ14[c.a], SinQ14[c.a])
		}
	}
}

func TestFold(t *testing.T) {
	t.Parallel()
	const l = 100
	cases := map[int64]int64{0: 0, 50: 50, 100: 100, 101: 99, 199: 1, 200: 0, 250: 50, -1: 1, -100: 100, -150: 50, -201: 1}
	for u, want := range cases {
		if got := Fold(u, l); got != want {
			t.Errorf("Fold(%d) = %d, want %d", u, got, want)
		}
	}
}

// 子彈任何年齡都在場內。
func TestBulletInsideField(t *testing.T) {
	t.Parallel()
	for seat := range uint8(rules.Seats) {
		for a := rules.AngleRange[seat][0]; a <= rules.AngleRange[seat][1]; a += 7 {
			for n := int64(0); n <= rules.BulletLifetime; n += 3 {
				p := BulletPos(seat, a, n)
				if p.X < 0 || p.X > rules.FieldW || p.Y < 0 || p.Y > rules.FieldH {
					t.Fatalf("seat %d angle %d n %d 出界：%v", seat, a, n, p)
				}
			}
		}
	}
}

// 路徑：n=0 與 n=D 恰為頭尾航點；n 超出範圍時夾住。
func TestTargetPosEndpoints(t *testing.T) {
	t.Parallel()
	for p := range uint16(rules.TotalPaths) {
		k := rules.KindMemoryCard
		if p >= rules.NormalPaths {
			k = rules.KindGPUBoss
		}
		d := rules.Kinds[k].PathTicks
		if TargetPos(p, k, 0) != Paths[p][0] || TargetPos(p, k, d) != Paths[p][rules.PathSegments] {
			t.Fatalf("路徑 %d 頭尾不符", p)
		}
		if TargetPos(p, k, -5) != Paths[p][0] || TargetPos(p, k, d+9) != Paths[p][rules.PathSegments] {
			t.Fatalf("路徑 %d 超出範圍沒有夾住", p)
		}
	}
}

// Go 的三角表與前端用的 shared/trig.json 逐項相等（sim 審查 2026-12-05）：TestTablesHash 只把兩者各自和固定雜湊比，
// 兩邊各自重產又各自更新雜湊時，彼此可能不同而沒有測試發現。
func TestTrigTablesMatchSharedJSON(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../../../shared/trig.json")
	if err != nil {
		t.Fatal(err)
	}
	var js struct {
		Cos []int32 `json:"cosQ14"`
		Sin []int32 `json:"sinQ14"`
	}
	if err := json.Unmarshal(raw, &js); err != nil {
		t.Fatal(err)
	}
	if len(js.Cos) != rules.AngleUnits || len(js.Sin) != rules.AngleUnits {
		t.Fatalf("trig.json 長度 %d／%d，要 %d", len(js.Cos), len(js.Sin), rules.AngleUnits)
	}
	for a := range rules.AngleUnits {
		if js.Cos[a] != CosQ14[a] || js.Sin[a] != SinQ14[a] {
			t.Fatalf("角度 %d：Go (%d, %d) ≠ trig.json (%d, %d)", a, CosQ14[a], SinQ14[a], js.Cos[a], js.Sin[a])
		}
	}
}
