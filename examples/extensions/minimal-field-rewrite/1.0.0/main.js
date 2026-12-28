defineExtension({
  hooks: {
    onOutboundRequest(ctx) {
      if (!ctx.outbound || !ctx.outbound.bodyAvailable) {
        return ctx.pass();
      }
      const body = ctx.outbound.body;
      if (!body || typeof body !== "object" || Array.isArray(body)) {
        return ctx.pass();
      }
      const patch = [];
      if (Object.prototype.hasOwnProperty.call(body, "unsupported_option")) {
        patch.push({ op: "remove", path: "/unsupported_option" });
      }
      const temperature =
        ctx.config && ctx.config.temperature != null
          ? Number(ctx.config.temperature)
          : 0.2;
      patch.push({ op: "add", path: "/temperature", value: temperature });

      const decision = ctx.rewriteRequest(patch, "field_rewritten");
      decision.audit = { changed: true, patch_count: patch.length };
      return decision;
    }
  }
});
