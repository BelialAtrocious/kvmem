import { Plugin } from "@opencode/plugin"

const consoleURL = "http://127.0.0.1:18199"
const providerID = "kvmem"
const modelID = "local"

type Backend = {
  state: string
  model?: string
  context?: number
  effective?: { max_tokens?: number }
  capabilities?: { efforts?: string[]; vision?: boolean }
}

// These controls belong to the backend. OpenCode only supplies reasoning_effort.
const backendFields = [
  "temperature", "top_p", "top_k", "min_p", "typical_p", "seed",
  "repetition_penalty", "repeat_penalty", "presence_penalty", "frequency_penalty",
  "max_tokens", "max_completion_tokens", "max_output_tokens", "n_predict",
  "reasoning_budget_tokens", "thinking_budget", "enable_thinking", "preserve_thinking",
  "context", "context_length", "num_ctx", "stop", "stop_sequences",
]

export default Plugin.define({
  id: "kvmem-backend",
  async setup(ctx) {
    const cached = await ctx.storage.get("backend") as { context: Backend; endpoint: string } | undefined
    let current: Backend | undefined = cached?.context
    let endpoint = cached?.endpoint ?? "http://127.0.0.1:18200/v1"
    let signature = ""
    let refreshing: Promise<void> | undefined

    const refresh = () => refreshing ??= (async () => {
      try {
        const [contextResponse, statusResponse] = await Promise.all([
          fetch(consoleURL + "/api/chat/context", { signal: AbortSignal.timeout(5000) }),
          fetch(consoleURL + "/api/launcher/status", { signal: AbortSignal.timeout(5000) }),
        ])
        if (!contextResponse.ok || !statusResponse.ok) return
        const next: Backend = await contextResponse.json()
        const status = await statusResponse.json() as { url?: string }
        // Keep the last known model while stopped; requests below report its state.
        if (next.state !== "ready" || !next.model || !next.context || !status.url) return
        const nextEndpoint = status.url.replace(/\/$/, "") + "/v1"
        const nextSignature = JSON.stringify([next.model, next.context, next.effective?.max_tokens,
          next.capabilities, nextEndpoint])
        current = next
        endpoint = nextEndpoint
        if (signature === nextSignature) return
        signature = nextSignature
        await ctx.storage.set("backend", { context: next, endpoint: nextEndpoint })
        await ctx.model.reload()
      } catch {
        // The backend may be stopped or loading a model.
      }
    })().finally(() => { refreshing = undefined })

    await ctx.model.transform((editor) => {
      if (!current?.model || !current.context) {
        editor.update(providerID, modelID, (model) => { model.enabled = false })
        return
      }
      const source = current
      editor.update(providerID, modelID, (model) => {
        model.enabled = true
        model.settings = { ...model.settings, baseURL: endpoint, encoding: "none", transport: "http" }
        model.modelID = source.model!
        model.name = "KVMem · " + source.model
        model.capabilities = {
          tools: true, input: source.capabilities?.vision ? ["text", "image"] : ["text"],
          output: ["text"], temperature: false,
        }
        model.compatibility = { ...model.compatibility, reasoningField: "reasoning_content",
          maxTokensField: "max_tokens", supportsPromptCacheKey: false }
        const output = source.effective?.max_tokens
        model.limit = { context: source.context!, input: source.context!,
          output: output && output > 0 ? Math.min(output, source.context!) : source.context! }
        model.variants = ["none", ...(source.capabilities?.efforts ?? [])]
          .filter((value, index, all) => all.indexOf(value) === index)
          .map((id) => ({ id, body: { reasoning_effort: id } }))
      })
    })
    await refresh()

    // Refresh before resolution so context and effort choices follow backend changes.
    await ctx.session.hook("experimental.model.resolve", async () => { await refresh() }, { providerID })
    await ctx.session.hook("http.request", async (event) => {
      if (event.request.method !== "POST") return
      const body = await event.request.clone().json() as Record<string, unknown>
      // OpenCode can send a tool screenshot as a separate image-only user turn.
      // KVMem's retrieval query needs text in that same turn. A text-only worker
      // must also receive an explicit omission note rather than unusable pixels.
      if (Array.isArray(body.messages)) {
        for (const message of body.messages) {
          if (!Array.isArray(message.content)) continue
          const hasImage = message.content.some((part: any) => part.type === "image_url")
          if (!hasImage) continue
          if (!current?.capabilities?.vision) {
            message.content = message.content.map((part: any) => part.type === "image_url"
              ? { type: "text", text: "[Image unavailable: this KVMem backend has vision disabled. Do not claim to have inspected the image; enable a matching vision encoder to inspect it.]" }
              : part)
          } else if (message.role === "user" && !message.content.some((part: any) =>
            part.type === "text" && typeof part.text === "string" && part.text.trim())) {
            message.content.unshift({ type: "text", text: "Inspect this image as part of the current task." })
          }
        }
      }
      for (const key of backendFields) delete body[key]
      // A model setting may carry nested template overrides from another selection.
      delete body.chat_template_kwargs
      delete body.reasoning
      const headers = new Headers(event.request.headers)
      headers.delete("content-length")
      event.request = new Request(event.request, { headers, body: JSON.stringify(body) })
    }, { providerID })

    const timer = setInterval(() => { void refresh() }, 5000)
    return () => clearInterval(timer)
  },
})
