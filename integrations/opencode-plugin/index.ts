import { Plugin } from "@opencode/plugin"

export default Plugin.define({
  id: "mirage",
  async setup(ctx) {
    await ctx.mcp.transform((editor) => {
      editor.set("mirage", { type: "local", command: ["mirage", "mcp"] })
    })
  },
})
