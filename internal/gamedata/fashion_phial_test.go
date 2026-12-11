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
	t.Parallel()
	tables := bundledTables(t)
	cases := []struct {
		itemID     uint32
		days       int
		targetSex  int32
		wantBuffID uint32
	}{
		{491, 1, FashionSexMale, 491},
		{492, 3, FashionSexMale, 491},
		{493, 7, FashionSexMale, 491},
		{494, 30, FashionSexMale, 491},
		{495, 15, FashionSexMale, 491},
		{481, 1, FashionSexFemale, 481},
		{485, 15, FashionSexFemale, 481},
	}
	for _, tc := range cases {
		def, ok := tables.FashionPhial(tc.itemID)
		if !ok {
			t.Fatalf("item %d must be recognized as a fashion phial", tc.itemID)
		}
		if def.BuffID != tc.wantBuffID {
			t.Fatalf("item %d buff id = %d, want %d", tc.itemID, def.BuffID, tc.wantBuffID)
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
	if buff, ok := tables.GlobalBuffForDefineType(2); !ok || buff.ID != 491 {
		t.Fatalf("FashionBecomeMale global buff = %+v ok=%v, want 491", buff, ok)
	}
	if buff, ok := tables.GlobalBuffForDefineType(1); !ok || buff.ID != 481 {
		t.Fatalf("FashionBecomeFemale global buff = %+v ok=%v, want 481", buff, ok)
	}
}

// TestFashionPhialGlobalBuffFallback 验证旧容器缺少 GlobalBuff 表时仍使用已确认的真实编号
//
// TestFashionPhialGlobalBuffFallback verifies older containers without GlobalBuff still use the confirmed real IDs
func TestFashionPhialGlobalBuffFallback(t *testing.T) {
	t.Parallel()
	tables := Empty()
	tables.Items[481] = ItemDef{ID: 481, Name: "Soul of Cross-dressing (1 Day)", BagItemTag: 29}
	tables.Items[495] = ItemDef{ID: 495, Name: "Roseheart (15 Days)", BagItemTag: 29}

	male, ok := tables.FashionPhial(495)
	if !ok || male.BuffID != 491 {
		t.Fatalf("fallback male buff = %+v ok=%v, want 491", male, ok)
	}
	female, ok := tables.FashionPhial(481)
	if !ok || female.BuffID != 481 {
		t.Fatalf("fallback female buff = %+v ok=%v, want 481", female, ok)
	}
}
