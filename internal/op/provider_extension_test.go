package op

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/bestruirui/octopus/internal/db"
	"github.com/bestruirui/octopus/internal/extension"
	"github.com/bestruirui/octopus/internal/model"
)

func TestChannelValidateAndPriceQuoteProvidersReversible(t *testing.T) {
	if err := db.InitDB("sqlite", filepath.Join(t.TempDir(), "op_providers.db"), false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := InitCache(); err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	pkgDir := filepath.Join(root, "biz-providers", "1.0.0")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: biz-providers
  name: Business Providers
  version: 1.0.0
runtime:
  type: javascript
  entrypoint: main.js
providers:
  - point: channel.validate
    function: validateChannel
  - point: model.price_quote
    function: quotePrice
`
	script := `
defineExtension({
  providers: {
    validateChannel(ctx) {
      if (ctx.channel.name.indexOf("deny-") === 0) {
        return { valid: false, message: "denied by business provider" };
      }
      return { valid: true };
    },
    quotePrice(ctx) {
      return { input: 3.0, output: 12.0, cacheRead: 0.3, cacheWrite: 1.5 };
    }
  }
});
`
	if err := os.WriteFile(filepath.Join(pkgDir, "manifest.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "main.js"), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}

	mgr, err := extension.NewManager(context.Background(), extension.Options{Dir: root, DB: db.GetDB()})
	if err != nil {
		t.Fatal(err)
	}
	extension.SetDefaultManager(mgr)
	t.Cleanup(func() { extension.SetDefaultManager(nil) })

	if _, err := mgr.Install(context.Background(), extension.InstallInput{
		ID:      "biz-providers",
		Version: "1.0.0",
		Enable:  true,
	}); err != nil {
		t.Fatal(err)
	}

	// ChannelCreate blocked by active provider.
	denied := &model.Channel{
		Name:           "deny-one",
		Type:           "openai",
		Enabled:        true,
		RateMultiplier: 1,
	}
	if err := ChannelCreate(denied, context.Background()); err == nil {
		t.Fatalf("expected ChannelCreate to fail when provider rejects")
	}

	// ChannelCreate allowed & ChannelUpdate blocked when renamed to deny-*.
	allowed := &model.Channel{
		Name:           "ok-one",
		Type:           "openai",
		Enabled:        true,
		RateMultiplier: 1,
	}
	if err := ChannelCreate(allowed, context.Background()); err != nil {
		t.Fatalf("expected ChannelCreate to succeed: %v", err)
	}
	badName := "deny-renamed"
	if _, err := ChannelUpdate(&model.ChannelUpdateRequest{ID: allowed.ID, Name: &badName}, context.Background()); err == nil {
		t.Fatalf("expected ChannelUpdate to fail when provider rejects renamed channel")
	}

	// LLMQuotePrice returns provider override.
	price, found, err := LLMQuotePrice(context.Background(), "custom-model", nil)
	if err != nil || !found || price.Input != 3.0 || price.Output != 12.0 {
		t.Fatalf("expected overridden quote, err=%v found=%v price=%+v", err, found, price)
	}

	// Disable extension -> both operations revert cleanly to built-in behavior.
	if _, err := mgr.SetEnabled(context.Background(), "biz-providers", false); err != nil {
		t.Fatal(err)
	}
	if err := ChannelCreate(&model.Channel{Name: "deny-after-disable", Type: "openai", Enabled: true, RateMultiplier: 1}, context.Background()); err != nil {
		t.Fatalf("expected ChannelCreate to succeed after provider disabled: %v", err)
	}
	priceAfter, foundAfter, err := LLMQuotePrice(context.Background(), "custom-model", nil)
	if err != nil || foundAfter || priceAfter.Input != 0 {
		t.Fatalf("expected built-in miss after provider disabled, err=%v found=%v price=%+v", err, foundAfter, priceAfter)
	}
}
