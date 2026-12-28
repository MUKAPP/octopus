package model

import (
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestResourceGenerationBeforeCreate(t *testing.T) {
	conn, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := conn.AutoMigrate(&Channel{}, &ChannelKey{}, &Group{}, &GroupItem{}, &APIKey{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}

	c1 := Channel{Name: "ch1", Type: "openai/chat_completions"}
	c2 := Channel{Name: "ch2", Type: "openai/chat_completions"}
	c3 := Channel{Name: "ch3", Type: "openai/chat_completions", Generation: 999}
	for _, c := range []*Channel{&c1, &c2, &c3} {
		if err := conn.Create(c).Error; err != nil {
			t.Fatalf("create channel %s: %v", c.Name, err)
		}
	}
	if c1.Generation <= 1 || c2.Generation <= 1 || c1.Generation == c2.Generation {
		t.Fatalf("expected unique positive generated channel generations, got c1=%d c2=%d", c1.Generation, c2.Generation)
	}
	if c3.Generation != 999 {
		t.Fatalf("expected explicit channel generation 999, got %d", c3.Generation)
	}

	g1 := Group{Name: "g1", Mode: GroupModeRoundRobin}
	g2 := Group{Name: "g2", Mode: GroupModeRoundRobin}
	for _, g := range []*Group{&g1, &g2} {
		if err := conn.Create(g).Error; err != nil {
			t.Fatalf("create group %s: %v", g.Name, err)
		}
	}
	if g1.Generation <= 1 || g2.Generation <= 1 || g1.Generation == g2.Generation {
		t.Fatalf("expected unique positive generated group generations, got g1=%d g2=%d", g1.Generation, g2.Generation)
	}

	k1 := APIKey{Name: "k1", APIKey: "sk-1"}
	k2 := APIKey{Name: "k2", APIKey: "sk-2"}
	for _, k := range []*APIKey{&k1, &k2} {
		if err := conn.Create(k).Error; err != nil {
			t.Fatalf("create apikey %s: %v", k.Name, err)
		}
	}
	if k1.Generation <= 1 || k2.Generation <= 1 || k1.Generation == k2.Generation {
		t.Fatalf("expected unique positive generated api_key generations, got k1=%d k2=%d", k1.Generation, k2.Generation)
	}
}

func TestSettingExtensionClientProfileValidate(t *testing.T) {
	validCases := []string{
		"",
		"  ",
		`{"exactAutoUserTexts":["[compressed]"],"autoUserWrapperTags":["system-reminder"],"trustedSourceKeys":["source"]}`,
		`{}`,
	}
	for _, val := range validCases {
		s := Setting{Key: SettingKeyExtensionClientProfile, Value: val}
		if err := s.Validate(); err != nil {
			t.Fatalf("expected valid setting for %q, got %v", val, err)
		}
	}

	invalidCases := []string{
		"not json",
		"[]",
		"123",
		`{"exactAutoUserTexts":"not-an-array"}`,
	}
	for _, val := range invalidCases {
		s := Setting{Key: SettingKeyExtensionClientProfile, Value: val}
		if err := s.Validate(); err == nil {
			t.Fatalf("expected error for invalid client profile %q", val)
		}
	}
}
