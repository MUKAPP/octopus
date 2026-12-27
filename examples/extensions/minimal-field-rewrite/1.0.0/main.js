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
      const decision = ctx.rewriteRequest([
        { op: "add", path: "/temperature", value: ctx.config.temperature }
      ], "field_rewritten");
      decision.audit = { changed: true, patch_count: 1 };
      return decision;
    }
  }
});
