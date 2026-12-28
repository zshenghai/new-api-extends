// Seedance / Seedream offline regression tests.
import test from "node:test";
import assert from "node:assert/strict";

import { meta, native, buildSubmitRequest, buildQueryRequest, parseSubmitEvent, parseSubmitResponse, extractUsage, extractUsageOnComplete } from "./plugin.js";

const P55 = "doubao-seedream-5-5-261028";
const PRO = "doubao-seedream-5-0-pro-260628";
const S25 = "doubao-seedance-2-5-260628";
const S25_FLASH = "doubao-seedance-2-5-flash-261115";
const S26 = "doubao-seedance-2-6-261215";
const S26_FLASH = "doubao-seedance-2-6-flash-261215";

const submitCtx = (model, requestBody) => ({
  model,
  upstreamModel: model,
  action: requestBody.image ? "image_to_image" : "text_to_image",
  apiKey: "test-key",
  baseUrl: "https://site1.example.invalid",
  requestBody: { model, ...requestBody },
  usagePurpose: "facts",
});

const completeCtx = (model) => ({ model, upstreamModel: model, action: "text_to_image", apiKey: "k", baseUrl: "b" });
const seedanceCtx = (model, requestBody) => ({
  model,
  upstreamModel: model,
  apiKey: "test-key",
  baseUrl: "https://site1.example.invalid",
  requestBody,
  usagePurpose: "facts",
});
const imageBody = (sizes, usage) => ({
  data: sizes.map((size, index) => ({ url: `https://cdn.example/${index}.png`, size })),
  usage,
});

test("版本与模型声明", () => {
  assert.equal(meta.author.name, "zshenghai");
  assert.equal(meta.version, "1.5.7");
  assert.ok(meta.models.includes(P55));
  assert.ok(meta.models.includes(PRO));
  assert.ok(meta.models.includes(S26));
  assert.ok(meta.models.includes(S26_FLASH));
});

test("5-5 三个互斥档位，其他图片模型仍是两档", () => {
  const schemaOf = (model) => meta.usageProfiles.find((p) => p.models.includes(model)).schema;
  assert.deepEqual(Object.keys(schemaOf(P55)).sort(), [
    "images_above_1_5k",
    "images_above_4_63m",
    "images_up_to_1_5k",
    "input_images",
    "layer_decomposition",
  ]);
  assert.deepEqual(Object.keys(schemaOf(PRO)).sort(), ["images_above_1_5k", "images_up_to_1_5k", "input_images", "layer_decomposition"]);
  // 5-5 的中档改成「1.5K 以上、≤4.63M」，避免与最高档混淆
  assert.match(schemaOf(P55).images_above_1_5k.description.zh, /4\.63M/);
});

test("5-5 提交预扣：每张只落一档", () => {
  assert.deepEqual(extractUsage(submitCtx(P55, { prompt: "cat", size: "1K" })), {
    images_up_to_1_5k: 1,
    images_above_1_5k: 0,
    images_above_4_63m: 0,
    input_images: 0,
    layer_decomposition: false,
  });
  const mid = extractUsage(submitCtx(P55, { prompt: "cat", size: "2K" }));
  assert.equal(mid.images_above_1_5k, 1);
  assert.equal(mid.images_above_4_63m, 0);
  const top = extractUsage(submitCtx(P55, { prompt: "cat", size: "2880x1620" }));
  assert.equal(top.images_above_1_5k, 0, "最高档不再计入中档");
  assert.equal(top.images_above_4_63m, 1);
  assert.equal(extractUsage(submitCtx(P55, { prompt: "cat", size: "3840x2160" })).images_above_4_63m, 1);
  assert.throws(() => extractUsage(submitCtx(P55, { prompt: "cat", size: "4096x2048" })), /pixel/);
  // 图层拆分（1K/1.5K/2K/auto）永远进不了最高档，仍按中档预留
  const layered = extractUsage(submitCtx(P55, { image: "https://cdn.example/a.png", layer_decomposition: true, size: "auto" }));
  assert.equal(layered.images_above_1_5k, 30);
  assert.equal(layered.images_above_4_63m, 0);
});

test("5-5 完成结算：三档互斥", () => {
  assert.deepEqual(extractUsageOnComplete(completeCtx(P55), { status: "SUCCESS" }, imageBody(["2360x1500", "4194x4194"], { generated_images: 2 })), {
    images_up_to_1_5k: 0,
    images_above_1_5k: 1,
    images_above_4_63m: 1,
  });
  assert.deepEqual(extractUsageOnComplete(completeCtx(P55), { status: "SUCCESS" }, imageBody(["2880x1620", "3840x2160"], { generated_images: 2, input_images: 2 })), {
    images_up_to_1_5k: 0,
    images_above_1_5k: 0,
    images_above_4_63m: 2,
    input_images: 2,
  });
  assert.deepEqual(extractUsageOnComplete(completeCtx(P55), { status: "SUCCESS" }, imageBody(["2048x2048", "1500x1000"], { generated_images: 2 })), {
    images_up_to_1_5k: 1,
    images_above_1_5k: 1,
    images_above_4_63m: 0,
  });
});

test("旧式按次比例仍按总张数预留", () => {
  const ctx = submitCtx(P55, { image: "https://cdn.example/a.png", layer_decomposition: true, size: "auto" });
  ctx.usagePurpose = "billing_ratios";
  assert.deepEqual(extractUsage(ctx), { image_count: 30 });
  const top = submitCtx(P55, { prompt: "cat", size: "2880x1620" });
  top.usagePurpose = "billing_ratios";
  assert.deepEqual(extractUsage(top), { image_count: 1 }, "最高档也要计入张数");
});

test("pro 完全没变", () => {
  const facts = extractUsageOnComplete(completeCtx(PRO), { status: "SUCCESS" }, imageBody(["2880x1620", "2048x2048"], { generated_images: 2 }));
  assert.deepEqual(facts, { images_up_to_1_5k: 0, images_above_1_5k: 2 });
  assert.throws(() => extractUsage(submitCtx(PRO, { prompt: "cat", size: "2880x1620" })), /pixel/);
});

test("1.5.4：Seedance 2.5 接受 4k，profile 的 enum 与示例同步", () => {
  const profile = meta.usageProfiles.find((p) => p.models.includes(S25));
  assert.ok(profile);
  assert.deepEqual(profile.schema.resolution.enum, ["480p", "720p", "1080p", "4k"]);
  const example = profile.examples.find((e) => e.label === "4k · 5s");
  assert.ok(example);
  assert.deepEqual(example.facts, { tokens: 972000, resolution: "4k", video_input: "none" });
  const facts = extractUsage(seedanceCtx(S25, { model: S25, metadata: { resolution: "4k", duration: 5 } }));
  assert.deepEqual(facts, { tokens: (5 * 3840 * 2160 * 24) / 1024, resolution: "4k", video_input: "none" });
  assert.throws(
    () => extractUsage(seedanceCtx(S25_FLASH, { model: S25_FLASH, metadata: { resolution: "4k", duration: 5 } })),
    /resolution must be one of 480p, 720p/
  );
});

test("1.5.4：Seedance 2.5 4k 结算 facts 保留 resolution=4k", () => {
  const task = { model: S25, upstreamModel: S25 };
  const facts = extractUsageOnComplete(
    task,
    { status: "SUCCESS" },
    { status: "succeeded", usage: { completion_tokens: 123456 }, content: { resolution: "4k" } }
  );
  assert.deepEqual(facts, { tokens: 123456, resolution: "4k" });
});

test("1.5.5：Seedance 2.6 标准版接受 720p/1080p/4k，拒绝 480p", () => {
  const factsOf = (resolution, extra) =>
    extractUsage(seedanceCtx(S26, { model: S26, metadata: { resolution, duration: 5, ...extra } }));
  assert.deepEqual(factsOf("720p"), { tokens: 108000, resolution: "720p", video_input: "none" });
  assert.deepEqual(factsOf("1080p"), { tokens: 243000, resolution: "1080p", video_input: "none" });
  assert.deepEqual(factsOf("4k"), { tokens: 972000, resolution: "4k", video_input: "none" });
  assert.throws(() => factsOf("480p"), /resolution must be one of 720p, 1080p, 4k/);
  const video = [{ type: "video_url", video_url: { url: "https://cdn.example/v.mp4" } }];
  assert.equal(factsOf("4k", { content: video }).video_input, "video");
  const legacy = seedanceCtx(S26, { model: S26, metadata: { resolution: "4k", duration: 5 } });
  legacy.usagePurpose = "billing_ratios";
  assert.equal(extractUsage(legacy), null, "2.6 未定义旧式按次比例，返回 1 时插件返回 null");
});

test("1.5.5：Seedance 2.6 flash 接受 480p/720p/1080p，拒绝 4k", () => {
  const factsOf = (resolution) =>
    extractUsage(seedanceCtx(S26_FLASH, { model: S26_FLASH, metadata: { resolution, duration: 5 } }));
  assert.deepEqual(factsOf("480p"), { tokens: (5 * 854 * 480 * 24) / 1024, resolution: "480p", video_input: "none" });
  assert.deepEqual(factsOf("720p"), { tokens: 108000, resolution: "720p", video_input: "none" });
  assert.deepEqual(factsOf("1080p"), { tokens: 243000, resolution: "1080p", video_input: "none" });
  assert.throws(() => factsOf("4k"), /resolution must be one of 480p, 720p, 1080p/);
});

test("1.5.5：两条 2.6 usage profile 的 enum 与示例", () => {
  const profileOf = (model) => meta.usageProfiles.find((p) => p.models.includes(model));
  const standard = profileOf(S26);
  const flash = profileOf(S26_FLASH);
  assert.ok(standard);
  assert.ok(flash);
  assert.deepEqual(standard.schema.resolution.enum, ["720p", "1080p", "4k"]);
  assert.deepEqual(standard.schema.video_input.enum, ["none", "video"]);
  assert.deepEqual(flash.schema.resolution.enum, ["480p", "720p", "1080p"]);
  assert.deepEqual(flash.schema.video_input.enum, ["none", "video"]);
  assert.deepEqual(standard.examples.find((e) => e.label === "4k · 5s").facts, {
    tokens: 972000,
    resolution: "4k",
    video_input: "none",
  });
  // 480p 示例按插件公式 5 × 854 × 480 × 24 / 1024 = 48037.5，示例四舍五入为 48038。
  assert.deepEqual(flash.examples.find((e) => e.label === "480p · 5s").facts, {
    tokens: 48038,
    resolution: "480p",
    video_input: "none",
  });
  assert.deepEqual(flash.examples.find((e) => e.label === "1080p · 5s").facts, {
    tokens: 243000,
    resolution: "1080p",
    video_input: "none",
  });
});

test("1.5.5：Seedance 2.6 标准版 4k 结算 facts 保留 resolution=4k 与 video_input", () => {
  const task = { model: S26, upstreamModel: S26 };
  for (const [videoInput, content] of [
    ["none", []],
    ["video", [{ type: "video_url", video_url: { url: "https://cdn.example/v.mp4" } }]],
  ]) {
    const submit = extractUsage(
      seedanceCtx(S26, { model: S26, metadata: { resolution: "4k", duration: 5, content } })
    );
    const completion = extractUsageOnComplete(
      task,
      { status: "SUCCESS" },
      { status: "succeeded", usage: { completion_tokens: 123456 }, content: { resolution: "4k" } }
    );
    assert.deepEqual({ ...submit, ...completion }, {
      tokens: 123456,
      resolution: "4k",
      video_input: videoInput,
    });
  }
});

test("1.5.5：meta.models 与 openai_video 声明包含两个 2.6 模型", () => {
  const video = meta.protocols.find((p) => p.name === "openai_video");
  for (const model of [S26, S26_FLASH]) {
    assert.ok(meta.models.includes(model));
    assert.ok(video.models.includes(model));
  }
});

test("1.5.5 回归：2.5 与 2.0 档位不变", () => {
  const profileOf = (model) => meta.usageProfiles.find((p) => p.models.includes(model));
  assert.deepEqual(profileOf(S25).schema.resolution.enum, ["480p", "720p", "1080p", "4k"]);
  assert.deepEqual(profileOf(S25_FLASH).schema.resolution.enum, ["480p", "720p"]);
  assert.deepEqual(profileOf("doubao-seedance-2-0-260128").schema.resolution.enum, ["480p", "720p", "1080p", "4k"]);
  assert.deepEqual(profileOf("doubao-seedance-2-0-fast-260128").schema.resolution.enum, ["480p", "720p"]);
  assert.deepEqual(profileOf("doubao-seedance-2-0-mini-260615").schema.resolution.enum, ["480p", "720p"]);
  assert.equal(
    extractUsage(seedanceCtx(S25, { model: S25, metadata: { resolution: "4k", duration: 5 } })).tokens,
    972000
  );
  assert.throws(
    () => extractUsage(seedanceCtx(S25_FLASH, { model: S25_FLASH, metadata: { resolution: "4k", duration: 5 } })),
    /resolution must be one of 480p, 720p/
  );
});

test("视频提交与查询保留原始素材、用量和帧率，移除金额且不改结算快照", () => {
  const content = { video_url: "https://cdn.example/a.mp4", last_frame_url: "https://cdn.example/f.png" };
  const data = { status: "succeeded", content, usage: { output_tokens: 7, cost: 91 }, frame_rate: 24, billing: [{ amount: 99 }] };
  const before = structuredClone(data);
  for (const hook of ["taskCreated", "taskStatus"]) {
    const reply = native[hook]({}, { task_id: "demo", status: "SUCCESS", data });
    assert.deepEqual(reply, { id: "demo", status: "succeeded", content, usage: { output_tokens: 7 }, frame_rate: 24 });
  }
  assert.deepEqual(data, before);
});

test("同步图片保留 URL 和 Base64，移除价格扩展", () => {
  const items = [{ url: "https://cdn.example/i.png" }, { b64_json: "YQ==" }];
  const data = { data: items, usage: { image_count: 2, unitPrice: 91 }, amount: 1 };
  assert.deepEqual(native.imageCreated({}, { data }), { data: items, usage: { image_count: 2 } });
});

test("渠道只改出站模型时，文生和参考视频沿用对客能力与计量", () => {
  for (const model of [S25, S25_FLASH, S26, S26_FLASH]) {
    const value = { model, duration: 5, resolution: "720p", content: [{ type: "text", text: "demo" }] };
    for (const video of [false, true]) {
      if (video) value.content.push({ type: "video_url", video_url: { url: "https://cdn.example/ref" } });
      const { requestBody } = native.createTask({ body: { kind: "json", value } });
      const ctx = seedanceCtx(model, requestBody);
      const mapped = { ...ctx, upstreamModel: "example-endpoint" };
      const sent = buildSubmitRequest(mapped);
      assert.deepEqual(sent.body, { ...value, model: "example-endpoint" });
      assert.equal(value.model, model);
      assert.deepEqual(extractUsage(mapped), extractUsage(ctx));
      assert.equal(extractUsage(mapped).video_input, video ? "video" : "none");
      assert.equal(buildQueryRequest({ ...mapped, taskId: "job" }).url, ctx.baseUrl + "/api/v3/contents/generations/tasks/job");
    }
  }
});

test("图片按对客模型计量，失败项不计入张数，返回张数冲突时拒绝结算", () => {
  const ctx = { ...submitCtx(P55, { prompt: "demo", size: "2K" }), upstreamModel: "example-image" };
  assert.equal(buildSubmitRequest(ctx).body.model, "example-image");
  assert.deepEqual(extractUsage(ctx), extractUsage({ ...ctx, upstreamModel: P55 }));
  const data = [{ b64_json: "AAAA", size: "2880x1620" }, { error: { code: "failed" } }];
  const raw = { data, usage: { generated_images: 1, input_images: 0, unitPrice: 1 }, quota: 1 };
  const expected = { images_up_to_1_5k: 0, images_above_1_5k: 0, images_above_4_63m: 1, input_images: 0 };
  assert.deepEqual(extractUsageOnComplete(ctx, {}, raw), expected);
  assert.deepEqual(native.imageCreated(ctx, { data: raw }), { data, usage: { generated_images: 1, input_images: 0 } });
  assert.equal(raw.quota, 1);
  assert.throws(() => extractUsageOnComplete(ctx, {}, { data, usage: { generated_images: 2 } }), /generated_images/);
});

test("流式图片保留原接口，按成功交付的图片结算，原生事件由宿主转发", () => {
  const ctx = { ...submitCtx(P55, { prompt: "demo", stream: true }), publicTaskId: "job" };
  assert.equal(buildSubmitRequest(ctx).responseType, "sse");
  const previous = globalThis.utils;
  globalThis.utils = { json: { clone: structuredClone } };
  try {
    let state;
    for (const value of [
      { type: "image_generation.partial_succeeded", image_index: 0, size: "2048x2048", b64_json: "AAAA" },
      { type: "image_generation.partial_failed", image_index: 1, error: { code: "failed" } },
      { type: "image_generation.completed", model: P55, usage: { generated_images: 1 } },
    ]) {
      const prior = structuredClone(state);
      const event = parseSubmitEvent(ctx, { data: JSON.stringify(value) }, state);
      assert.deepEqual(state, prior);
      state = event.state;
    }
    const done = parseSubmitEvent(ctx, { data: "[DONE]" }, state);
    assert.equal(done.done, true);
    const parsed = parseSubmitResponse(ctx, { body: done.state });
    assert.equal(parsed.immediate.status, "SUCCESS");
    assert.equal(extractUsageOnComplete(ctx, parsed.immediate, parsed.taskData).images_above_1_5k, 1);
  } finally {
    if (previous === undefined) delete globalThis.utils;
    else globalThis.utils = previous;
  }
});
