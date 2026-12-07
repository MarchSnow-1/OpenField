// 本文件用真实协议数据验证跨性别时装药水的名称族识别与时长解析
//
// This file verifies cross-gender fashion phial name-family recognition and duration parsing against the real protocol data
package gamedata

import (
	"testing"
	"time"
)

// TestBundledFashionPhials 验证同类药水按静态表通用识别，且普通药剂不会被误判
//
// TestBundledFashionPhials verifies generic static-table recognition for the phial family while ordinary potions stay excluded
func TestBundledFashionPhials(t *testing.T) {
	tables := bundledTables(t)
	cases := []struct {
		itemID    uint32
		days      int
		targetSex int32
	}{
		{491, 1, FashionSexMale},
		{492, 3, FashionSexMale},
		{493, 7, FashionSexMale},
		{494, 30, FashionSexMale},
		{495, 15, FashionSexMale},
		{481, 1, FashionSexFemale},
		{485, 15, FashionSexFemale},
	}
	for _, tc := range cases {
		def, ok := tables.FashionPhial(tc.itemID)
		if !ok {
			t.Fatalf("item %d must be recognized as a fashion phial", tc.itemID)
		}
		if def.BuffID == 0 {
			t.Fatalf("item %d has no buff id", tc.itemID)
		}
		if def.TargetSex != tc.targetSex {
			t.Fatalf("item %d target sex = %d, want %d", tc.itemID, def.TargetSex, tc.targetSex)
		}
		want := time.Duration(tc.days) * 24 * time.Hour
		if def.Duration != want {
			t.Fatalf("item %d duration = %v, want %v", tc.itemID, def.Duration, want)
		}
	}

	if _, ok := tables.FashionPhial(471); ok {
		t.Fatal("hide-and-seek potion 471 must not be treated as a fashion phial")
	}
	if _, ok := tables.FashionPhial(10); ok {
		t.Fatal("currency item 10 must not be treated as a fashion phial")
	}
	if _, ok := tables.FashionPhial(0); ok {
		t.Fatal("item 0 must not be treated as a fashion phial")
	}
}
