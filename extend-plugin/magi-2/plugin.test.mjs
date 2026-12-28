// MAGI-2 本地回归
//   node --test plugin.test.mjs
import test from "node:test";
import assert from "node:assert/strict";

import {
  meta,
  native,
  buildSubmitRequest,
  parseSubmitResponse,
  extractUsage,
  extractUsageOnComplete,
  buildQueryRequest,
  parseTaskResult,
  listArtifacts,
  buildContentRequest,
} from "./plugin.js";

const BASE_URL = "https://site1.example.invalid";
const KEY = "offline-placeholder";

function baseBody() {
  return {
    model: "magi-2",
    parts: [{ type: "text", text: "A cat surfing on a wave" }],
    duration: 5,
    aspectRatio: "16:9",
  };
}

function decode(body) {
  return native.createGeneration({ body: { kind: "json", value: body } });
}

function driverContext(intent, extra) {
  return Object.assign(
    {
      model: intent.model,
      upstreamModel: intent.model,
      action: intent.action,
      apiKey: KEY,
      baseUrl: BASE_URL,
      requestBody: intent.requestBody,
      usagePurpose: "facts",
    },
    extra || {}
  );
}

function build(body, extra) {
  const intent = decode(body);
  const ctx = driverContext(intent, extra);
  return { intent, ctx, descriptor: buildSubmitRequest(ctx) };
}

function imagePart(media) {
  return { type: "reference_image", image: media };
}

function videoPart(media) {
  return { type: "reference_video", video: media };
}

function audioPart(media) {
  return { type: "reference_audio", audio: media };
}

test("meta：插件清单、路由与计量 schema", () => {
  assert.equal(meta.apiVersion, 1);
  assert.equal(meta.key, "magi-2");
  assert.equal(meta.name, "MAGI-2");
  assert.equal(meta.version, "1.0.2");
  assert.deepEqual(meta.models, ["magi-2"]);
  assert.equal(meta.baseUrl, undefined);
  assert.equal(meta.author.name, "zshenghai");
  assert.equal(meta.fetchMode, "per_task");
  assert.equal(meta.icon, "text:MAGI");
  assert.match(meta.icon, /^text(:.*)?$/);
  assert.equal("channelTypes" in meta, false);
  assert.equal("protocols" in meta, false);
  assert.equal("usageProfiles" in meta, false);
  assert.ok(meta.description.en && meta.description.zh);
  assert.ok(Object.keys(meta.description).includes("en"));

  assert.deepEqual(meta.routes, [
    { method: "POST", path: "/v2/generations", type: "submit", decode: "createGeneration", render: "taskCreated" },
    { method: "GET", path: "/v2/generations/:task_id", type: "query", render: "taskStatus" },
  ]);
  for (const route of meta.routes) {
    assert.ok(!route.path.startsWith("/v1/tasks"));
    assert.ok(!route.path.startsWith("/assets"));
    assert.ok(!route.path.startsWith("/console"));
  }

  assert.deepEqual(meta.usageSchema.duration, {
    type: "number",
    unit: "second",
    description: { en: "Video generation unit price", zh: "视频生成单价" },
  });
  assert.deepEqual(meta.usageSchema.resolution.enum, ["1080p"]);
  assert.deepEqual(meta.usageSchema.resolution.enumLabels, { "1080p": { en: "1080p", zh: "1080p" } });
  assert.deepEqual(meta.usageSchema.resolution.description, { en: "Output video resolution", zh: "输出视频分辨率" });
  assert.ok(meta.usageExamples.length >= 2);
  for (const example of meta.usageExamples) {
    assert.deepEqual(Object.keys(example.facts).sort(), ["duration", "resolution"]);
    assert.equal(example.facts.resolution, "1080p");
    assert.ok(Number.isInteger(example.facts.duration) && example.facts.duration > 0);
  }
  assert.deepEqual(meta.usageExamples.find((example) => example.facts.duration === 5).facts, {
    duration: 5,
    resolution: "1080p",
  });
  assert.deepEqual(meta.usageExamples.find((example) => example.facts.duration === 30).facts, {
    duration: 30,
    resolution: "1080p",
  });
});

test("提交校验：合法文生视频与参考素材", () => {
  const intent = decode(baseBody());
  assert.equal(intent.kind, "submit");
  assert.equal(intent.model, "magi-2");
  assert.equal(intent.action, "text_to_video");
  assert.deepEqual(intent.requestBody, baseBody());

  const parts = [
    { type: "text", text: "Reference everything" },
    imagePart({ assetId: "987654321" }),
    imagePart({ assetId: "9223372036854775807" }),
    imagePart({ url: "asset://123" }),
    imagePart({ url: "https://cdn.example.com/ref.png" }),
    videoPart({ assetId: "42" }),
    videoPart({ url: "https://cdn.example.com/ref.mp4?token=abc" }),
    audioPart({ url: "asset://999" }),
    audioPart({ url: "https://cdn.example.com/ref.mp3" }),
  ];
  const withMedia = baseBody();
  withMedia.parts = parts;
  const resolved = decode(withMedia);
  assert.equal(resolved.action, "reference_to_video");
  assert.deepEqual(resolved.requestBody.parts, parts);

  const onlyImage = baseBody();
  onlyImage.parts = [{ type: "text", text: "Image reference" }, imagePart({ url: "https://cdn.example.com/a.png" })];
  assert.equal(decode(onlyImage).action, "image_to_video");

  const maximumUrl = "https://cdn.example.com/" + "a".repeat(8192 - "https://cdn.example.com/".length);
  const boundary = baseBody();
  boundary.parts = [{ type: "text", text: "Long URL" }, imagePart({ url: maximumUrl })];
  assert.equal(decode(boundary).requestBody.parts[1].image.url, maximumUrl);
});

test("提交校验：参考素材数量上限", () => {
  const images = baseBody();
  images.parts = [{ type: "text", text: "10 images" }];
  for (let index = 0; index < 10; index++) images.parts.push(imagePart({ assetId: String(index + 1) }));
  assert.equal(decode(images).requestBody.parts.length, 11);

  const tooManyImages = baseBody();
  tooManyImages.parts = [{ type: "text", text: "11 images" }];
  for (let index = 0; index < 11; index++) tooManyImages.parts.push(imagePart({ url: "https://cdn.example.com/" + index + ".png" }));
  assert.throws(() => decode(tooManyImages), /at most 10 reference_image/);

  const videos = baseBody();
  videos.parts = [{ type: "text", text: "5 videos" }];
  for (let index = 0; index < 5; index++) videos.parts.push(videoPart({ url: "https://cdn.example.com/" + index + ".mp4" }));
  assert.equal(decode(videos).requestBody.parts.length, 6);

  const tooManyVideos = baseBody();
  tooManyVideos.parts = [{ type: "text", text: "6 videos" }];
  for (let index = 0; index < 6; index++) tooManyVideos.parts.push(videoPart({ url: "https://cdn.example.com/" + index + ".mp4" }));
  assert.throws(() => decode(tooManyVideos), /at most 5 reference_video/);

  const audios = baseBody();
  audios.parts = [{ type: "text", text: "5 audios" }];
  for (let index = 0; index < 5; index++) audios.parts.push(audioPart({ url: "https://cdn.example.com/" + index + ".mp3" }));
  assert.equal(decode(audios).requestBody.parts.length, 6);

  const tooManyAudios = baseBody();
  tooManyAudios.parts = [{ type: "text", text: "6 audios" }];
  for (let index = 0; index < 6; index++) tooManyAudios.parts.push(audioPart({ url: "https://cdn.example.com/" + index + ".mp3" }));
  assert.throws(() => decode(tooManyAudios), /at most 5 reference_audio/);

  const tooManyParts = baseBody();
  tooManyParts.parts = [{ type: "text", text: "22 items" }];
  for (let index = 0; index < 21; index++) tooManyParts.parts.push(imagePart({ assetId: String(index + 1) }));
  assert.throws(() => decode(tooManyParts), /parts must contain 1 to 21 items/);
});

test("提交校验：text 数量、码点与空文本", () => {
  assert.throws(() => decode({ ...baseBody(), parts: [] }), /parts must contain 1 to 21 items/);
  assert.throws(() => decode({ ...baseBody(), parts: [imagePart({ url: "https://cdn.example.com/a.png" })] }), /exactly one non-blank text part/);

  const twoTexts = baseBody();
  twoTexts.parts = [
    { type: "text", text: "one" },
    { type: "text", text: "two" },
  ];
  assert.throws(() => decode(twoTexts), /exactly one non-blank text part/);

  for (const blank of ["", "   ", "\t\n"]) {
    const body = baseBody();
    body.parts = [{ type: "text", text: blank }];
    assert.throws(() => decode(body), /text part must not be blank/);
  }

  const exact = baseBody();
  exact.parts = [{ type: "text", text: "a".repeat(15000) }];
  assert.equal(decode(exact).requestBody.parts[0].text.length, 15000);
  const over = baseBody();
  over.parts = [{ type: "text", text: "a".repeat(15001) }];
  assert.throws(() => decode(over), /at most 15000 Unicode code points/);

  const exactEmoji = baseBody();
  exactEmoji.parts = [{ type: "text", text: "😀".repeat(15000) }];
  assert.equal(decode(exactEmoji).requestBody.parts[0].text, "😀".repeat(15000));
  const overEmoji = baseBody();
  overEmoji.parts = [{ type: "text", text: "😀".repeat(15001) }];
  assert.throws(() => decode(overEmoji), /at most 15000 Unicode code points/);
});

test("提交校验：素材标识、URL 形式与 role/未知类型拒绝", () => {
  for (const assetId of ["0", "01", "-1", "abc", "9223372036854775808", "1.0", 123, null]) {
    const body = baseBody();
    body.parts = [{ type: "text", text: "bad id" }, imagePart({ assetId })];
    assert.throws(() => decode(body), /assetId must be a positive int64 decimal string/);
  }
  for (const url of ["asset://0", "asset://01", "asset://abc", "asset://123/extra", "asset://-1"]) {
    const body = baseBody();
    body.parts = [{ type: "text", text: "bad asset" }, imagePart({ url })];
    assert.throws(() => decode(body), /asset reference must be asset:\/\/<positive integer>/);
  }
  for (const url of [
    "http://cdn.example.com/a.png",
    "data:image/png;base64,AAAA",
    "data:image/png;base64,AAAA",
    "ftp://cdn.example.com/a.png",
    "//cdn.example.com/a.png",
    "https://site2.example.invalid:pass@cdn.example.com/a.png",
    "https://cdn.example.com/a.png#fragment",
    "https://cdn.example.com/a b.png",
    "https://",
    "https:///path",
    "https://cdn.example.com/" + "a".repeat(8192),
    "",
    123,
    null,
  ]) {
    const body = baseBody();
    body.parts = [{ type: "text", text: "bad url" }, imagePart({ url })];
    assert.throws(() => decode(body), /url/);
  }

  const both = baseBody();
  both.parts = [{ type: "text", text: "both" }, imagePart({ assetId: "1", url: "https://cdn.example.com/a.png" })];
  assert.throws(() => decode(both), /only one of assetId or url/);

  const neither = baseBody();
  neither.parts = [{ type: "text", text: "neither" }, imagePart({})];
  assert.throws(() => decode(neither), /must contain assetId or url/);

  const missingMedia = baseBody();
  missingMedia.parts = [{ type: "text", text: "missing" }, { type: "reference_video" }];
  assert.throws(() => decode(missingMedia), /parts\[1\]\.video is required/);

  const rolePart = baseBody();
  rolePart.parts = [
    { type: "text", text: "role" },
    { type: "reference_image", role: "first_frame", image: { url: "https://cdn.example.com/a.png" } },
  ];
  assert.throws(() => decode(rolePart), /role is not supported/);

  const roleMedia = baseBody();
  roleMedia.parts = [
    { type: "text", text: "role media" },
    imagePart({ url: "https://cdn.example.com/a.png", role: "first_frame" }),
  ];
  assert.throws(() => decode(roleMedia), /role is not supported/);

  for (const type of ["image", "reference_media", "", null, 5]) {
    const body = baseBody();
    body.parts = [{ type: "text", text: "unknown" }, { type, image: { assetId: "1" } }];
    assert.throws(() => decode(body), /type is not supported|must be an object|is required/);
  }
  const unknownPartField = baseBody();
  unknownPartField.parts = [{ type: "text", text: "extra field" }, { type: "reference_image", image: { assetId: "1" }, extra: true }];
  assert.throws(() => decode(unknownPartField), /unknown field extra/);

  const unknownMediaField = baseBody();
  unknownMediaField.parts = [{ type: "text", text: "extra media field" }, imagePart({ assetId: "1", extra: true })];
  assert.throws(() => decode(unknownMediaField), /unknown field extra/);

  for (const bad of [null, "text", [], 5]) {
    const body = baseBody();
    body.parts = [bad];
    assert.throws(() => decode(body), /must be an object/);
  }
  assert.throws(() => decode({ ...baseBody(), parts: "text" }), /parts must be an array/);
  assert.throws(() => decode({ ...baseBody(), parts: undefined }), /parts must be an array/);
});

test("提交校验：duration 边界与类型", () => {
  for (const duration of [-1, 1, 5, 30, 3600]) {
    const body = baseBody();
    body.duration = duration;
    assert.equal(decode(body).requestBody.duration, duration);
  }
  for (const duration of [0, -2, 1.5, "5", true, 3601, null, undefined, Number.NaN]) {
    const body = baseBody();
    if (duration === undefined) delete body.duration;
    else body.duration = duration;
    assert.throws(() => decode(body), /duration/);
  }
  const missing = baseBody();
  delete missing.duration;
  assert.throws(() => decode(missing), /duration is required/);
});

test("提交校验：aspectRatio、resolution、seed、safetyIdentifier 与布尔字段", () => {
  for (const aspectRatio of ["adaptive", "1:1", "16:9", "1024:768", "99999:1"]) {
    const body = baseBody();
    body.aspectRatio = aspectRatio;
    assert.equal(decode(body).requestBody.aspectRatio, aspectRatio);
  }
  for (const aspectRatio of ["0:9", "01:9", "9:01", "123456:9", "9:123456", "16:9:1", "16x9", "adaptive ", "Adaptive", "", 5, null]) {
    const body = baseBody();
    body.aspectRatio = aspectRatio;
    assert.throws(() => decode(body), /aspectRatio/);
  }
  const missingAspect = baseBody();
  delete missingAspect.aspectRatio;
  assert.throws(() => decode(missingAspect), /aspectRatio is required/);

  for (const resolution of [undefined, null, "", "   ", "\t", "1080p"]) {
    const body = baseBody();
    if (resolution === undefined) delete body.resolution;
    else body.resolution = resolution;
    const intent = decode(body);
    if (resolution === undefined) assert.equal("resolution" in intent.requestBody, false);
    else assert.equal(intent.requestBody.resolution, resolution);
  }
  for (const resolution of ["720p", "1080P", " 1080p ", "4k", 1080, true, [], {}]) {
    const body = baseBody();
    body.resolution = resolution;
    assert.throws(() => decode(body), /resolution must be 1080p/);
  }

  for (const seed of [-1, 0, 1, 4294967295]) {
    const body = baseBody();
    body.seed = seed;
    assert.equal(decode(body).requestBody.seed, seed);
  }
  for (const seed of [-2, 4294967296, 1.5, "1", null, true]) {
    const body = baseBody();
    body.seed = seed;
    assert.throws(() => decode(body), /seed/);
  }

  for (const safetyIdentifier of ["abc", "trace-123", "a".repeat(64), "!~"]) {
    const body = baseBody();
    body.safetyIdentifier = safetyIdentifier;
    assert.equal(decode(body).requestBody.safetyIdentifier, safetyIdentifier);
  }
  for (const safetyIdentifier of ["", "a".repeat(65), "has space", "tab\there", "line\nbreak", "中文", "é", null, 5, true]) {
    const body = baseBody();
    body.safetyIdentifier = safetyIdentifier;
    assert.throws(() => decode(body), /safetyIdentifier/);
  }

  for (const name of ["enhancePrompt", "generateAudio", "watermark"]) {
    for (const value of [true, false]) {
      const body = baseBody();
      body[name] = value;
      assert.equal(decode(body).requestBody[name], value);
    }
    for (const value of [null, 0, 1, "true", "false", [], {}]) {
      const body = baseBody();
      body[name] = value;
      assert.throws(() => decode(body), new RegExp(name + " must be a boolean"));
    }
  }
});

test("提交校验：未知顶层字段、模型与 JSON 请求体", () => {
  for (const key of ["prompt", "metadata", "callback_url", "role", "image", "n", "seconds"]) {
    const body = baseBody();
    body[key] = "value";
    assert.throws(() => decode(body), new RegExp("unknown field: " + key));
  }
  for (const model of [undefined, null, "", "   ", 5, {}]) {
    const body = baseBody();
    if (model === undefined) delete body.model;
    else body.model = model;
    assert.throws(() => decode(body), /model/);
  }
  assert.throws(() => decode([baseBody()]), /request body must be an object/);
  assert.throws(() => decode(null), /request body must be an object/);
  assert.throws(() => native.createGeneration({ body: { kind: "none" } }), /JSON body required/);
  assert.throws(() => native.createGeneration({ body: { kind: "form", fields: {} } }), /JSON body required/);
  assert.throws(
    () => native.createGeneration({ body: { kind: "multipart", fields: {}, files: [] } }),
    /JSON body required/
  );
  assert.throws(() => native.createGeneration({}), /JSON body required/);
});

test("构建上游请求：URL、Bearer、白名单与不注入未给字段", () => {
  const body = baseBody();
  const { descriptor } = build(body);
  assert.equal(descriptor.url, "https://site1.example.invalid/v2/generations");
  assert.equal(descriptor.method, "POST");
  assert.deepEqual(descriptor.headers, {
    "Content-Type": "application/json",
    Accept: "application/json",
    Authorization: "Bearer offline-placeholder",
  });
  assert.deepEqual(descriptor.body, {
    model: "magi-2",
    parts: [{ type: "text", text: "A cat surfing on a wave" }],
    duration: 5,
    aspectRatio: "16:9",
  });
  assert.deepEqual(Object.keys(descriptor.body), ["model", "parts", "duration", "aspectRatio"]);
  for (const key of ["resolution", "enhancePrompt", "generateAudio", "seed", "watermark", "safetyIdentifier"]) {
    assert.equal(key in descriptor.body, false, key + " must not be injected");
  }

  const optional = {
    ...baseBody(),
    resolution: "1080p",
    enhancePrompt: false,
    generateAudio: false,
    watermark: true,
    seed: 0,
    safetyIdentifier: "trace-123",
  };
  const forwarded = build(optional).descriptor.body;
  assert.deepEqual(forwarded, {
    model: "magi-2",
    parts: optional.parts,
    duration: 5,
    aspectRatio: "16:9",
    resolution: "1080p",
    enhancePrompt: false,
    generateAudio: false,
    seed: 0,
    watermark: true,
    safetyIdentifier: "trace-123",
  });

  const nullResolution = { ...baseBody(), resolution: null };
  assert.equal(build(nullResolution).descriptor.body.resolution, null);

  const mapped = build(baseBody(), { upstreamModel: "magi-2-mapped" });
  assert.equal(mapped.intent.model, "magi-2");
  assert.equal(mapped.descriptor.body.model, "magi-2-mapped");
  const parts = mapped.descriptor.body.parts;
  assert.deepEqual(parts, baseBody().parts);
});

test("解析提交响应：202 字符串 id、大整数不丢精度、缺 id 与非 2xx", () => {
  const response = {
    statusCode: 202,
    headers: { Location: ["/v2/generations/987654321"] },
    body: { id: "987654321" },
  };
  assert.deepEqual(parseSubmitResponse({}, response), { taskId: "987654321", taskData: { id: "987654321" } });

  const maxInt64 = parseSubmitResponse({}, { statusCode: 202, body: { id: "9223372036854775807" } });
  assert.equal(maxInt64.taskId, "9223372036854775807");
  assert.equal(typeof maxInt64.taskId, "string");
  assert.deepEqual(maxInt64.taskData, { id: "9223372036854775807" });
  assert.equal(parseSubmitResponse({}, { statusCode: 200, body: { id: "1" } }).taskId, "1");

  assert.throws(() => parseSubmitResponse({}, { statusCode: 202, body: {} }), /missing task id/);
  assert.throws(() => parseSubmitResponse({}, { statusCode: 202, body: { id: "" } }), /missing task id/);
  assert.throws(() => parseSubmitResponse({}, { statusCode: 202, body: { id: null } }), /missing task id/);
  assert.throws(() => parseSubmitResponse({}, { statusCode: 202, body: { id: 987 } }), /positive int64/);
  assert.throws(() => parseSubmitResponse({}, { statusCode: 202, body: { id: "0123" } }), /positive int64/);
  assert.throws(() => parseSubmitResponse({}, { statusCode: 202, body: { id: "9223372036854775808" } }), /positive int64/);
  assert.throws(() => parseSubmitResponse({}, { statusCode: 202, body: null }), /invalid submit response/);
  assert.throws(() => parseSubmitResponse({}, { statusCode: 202, body: "text" }), /invalid submit response/);

  assert.throws(
    () => parseSubmitResponse({}, { statusCode: 400, body: { error: { code: "invalid_request", message: "bad prompt" } } }),
    /HTTP 400.*bad prompt/
  );
  assert.throws(
    () => parseSubmitResponse({}, { statusCode: 500, body: "internal error" }),
    /HTTP 500/
  );
});

test("查询请求：GET 官方原生路径与 Bearer", () => {
  const descriptor = buildQueryRequest({ baseUrl: BASE_URL, apiKey: KEY, taskId: "987654321" });
  assert.equal(descriptor.url, BASE_URL + "/v2/generations/987654321");
  assert.equal(descriptor.method, "GET");
  assert.deepEqual(descriptor.headers, {
    Accept: "application/json",
    Authorization: "Bearer " + KEY,
  });
  assert.equal("body" in descriptor, false);
});

test("状态映射：queued/processing/succeeded/failed/canceled/未知与空 URL", () => {
  assert.deepEqual(parseTaskResult({}, { status: "queued" }), { status: "QUEUED" });
  assert.deepEqual(parseTaskResult({}, { status: "processing" }), { status: "IN_PROGRESS" });

  const success = parseTaskResult({}, {
    id: "1",
    status: "succeeded",
    output: {
      videoUrl: "https://cdn.example.com/video.mp4",
      urlExpiresAt: "2026-12-25T00:00:00Z",
      duration: 6,
      aspectRatio: "16:9",
      resolution: "1080p",
      seed: 42,
      width: 1920,
      height: 1080,
      mediaDuration: 6,
    },
    error: null,
    createdAt: "2026-12-25T00:00:00Z",
    safetyIdentifier: null,
  });
  assert.deepEqual(success, { status: "SUCCESS", url: "https://cdn.example.com/video.mp4" });

  for (const body of [
    { status: "succeeded", output: { videoUrl: null, urlExpiresAt: null } },
    { status: "succeeded", output: {} },
    { status: "succeeded", output: null },
    { status: "succeeded" },
  ]) {
    const result = parseTaskResult({}, body);
    assert.equal(result.status, "SUCCESS");
    assert.equal("url" in result, false);
  }
  assert.deepEqual(parseTaskResult({}, { status: "succeeded", output: { videoUrl: "  https://cdn.example.com/v.mp4  " } }), {
    status: "SUCCESS",
    url: "https://cdn.example.com/v.mp4",
  });

  assert.deepEqual(parseTaskResult({}, { status: "failed", error: { code: "E1", message: "blocked" } }), {
    status: "FAILURE",
    reason: "blocked",
  });
  assert.deepEqual(parseTaskResult({}, { status: "failed", error: { code: "E2" } }), {
    status: "FAILURE",
    reason: "E2",
  });
  assert.deepEqual(parseTaskResult({}, { status: "failed", error: { code: "E3", message: "   " } }), {
    status: "FAILURE",
    reason: "E3",
  });
  assert.deepEqual(parseTaskResult({}, { status: "failed", error: null }), {
    status: "FAILURE",
    reason: "failed",
  });
  assert.deepEqual(parseTaskResult({}, { status: "canceled", error: null }), {
    status: "FAILURE",
    reason: "canceled",
  });
  assert.deepEqual(parseTaskResult({}, { status: "canceled", error: { message: "user canceled" } }), {
    status: "FAILURE",
    reason: "user canceled",
  });

  assert.deepEqual(parseTaskResult({}, { status: "paused" }), {
    status: "UNKNOWN",
    reason: "unrecognized status: paused",
  });
  assert.deepEqual(parseTaskResult({}, {}), { status: "UNKNOWN", reason: "unrecognized status: " });
  assert.deepEqual(parseTaskResult({}, null), { status: "UNKNOWN", reason: "invalid task response" });
  assert.deepEqual(parseTaskResult({}, []), { status: "UNKNOWN", reason: "invalid task response" });
});

test("后台制品：旧单和新单从原生快照预览，签名保留且不附加渠道凭据", () => {
  const videoUrl = "https://cdn.example.invalid/movie?sig=a%2Bb+c%3D&expires=123";
  for (const producerVersion of ["1.0.0", meta.version]) {
    const data = { status: "succeeded", output: { videoUrl } };
    const task = { status: "SUCCESS", producerVersion, data };
    assert.deepEqual(listArtifacts(task), [{ key: "video", type: "video" }]);
    for (const method of ["GET", "HEAD"]) {
      const clientRequest = { method, headers: { Range: "bytes=1-3" } };
      const ctx = { ...task, artifactKey: "video", clientRequest, apiKey: KEY };
      assert.deepEqual(buildContentRequest(ctx), { url: videoUrl, method, credentialless: true });
    }
    const artifacts = { video: { url: BASE_URL + "/gateway-preview" } };
    assert.equal(native.taskStatus({ artifacts }, task).output.videoUrl, videoUrl);
  }
});

test("后台制品：未成功、缺少或不合法的视频地址均不展示，也不能取内容", () => {
  const videoUrl = "https://cdn.example.invalid/video.mp4";
  const data = { status: "succeeded", output: { videoUrl } };
  const ctx = { artifactKey: "video", clientRequest: { method: "GET" } };
  const invalid = [
    { status: "IN_PROGRESS", data }, { status: "FAILURE", data },
    { status: "SUCCESS" }, { status: "SUCCESS", data: { output: null } },
    ...[undefined, null, "", "  ", [videoUrl], "asset://42", "data:video/mp4,abc", "http://cdn.example.invalid/a",
      "https://user@cdn.example.invalid/a", videoUrl + "#fragment", videoUrl + "\r\nX-Test: a"]
      .map(value => ({ status: "SUCCESS", data: { output: { videoUrl: value } } })),
  ];
  for (const task of invalid) {
    assert.deepEqual(listArtifacts(task), []);
    assert.throws(() => buildContentRequest({ ...ctx, ...task }), /artifact_not_found/);
  }
  const ok = { ...ctx, status: "SUCCESS", data };
  assert.throws(() => buildContentRequest({ ...ok, artifactKey: "image" }), /artifact_not_found/);
  assert.throws(() => buildContentRequest({ ...ok, clientRequest: { method: "POST" } }), /artifact_not_found/);
});

test("提交预扣计量：duration 与 resolution，-1 按 30 秒预留", () => {
  assert.deepEqual(extractUsage(build(baseBody()).ctx), { duration: 5, resolution: "1080p" });

  for (const [duration, expected] of [
    [1, 1],
    [30, 30],
    [3600, 3600],
    [-1, 30],
  ]) {
    const body = baseBody();
    body.duration = duration;
    assert.deepEqual(extractUsage(build(body).ctx), { duration: expected, resolution: "1080p" });
  }
  for (const resolution of [null, "", "   ", "1080p"]) {
    const body = { ...baseBody(), resolution };
    assert.deepEqual(extractUsage(build(body).ctx), { duration: 5, resolution: "1080p" });
  }

  for (const resolution of [undefined, null, "", "   ", "1080p"]) {
    const body = baseBody();
    if (resolution === undefined) delete body.resolution;
    else body.resolution = resolution;
    assert.deepEqual(extractUsage({ requestBody: body, usagePurpose: "facts" }), {
      duration: 5,
      resolution: "1080p",
    });
  }

  const mapped = build(baseBody(), { upstreamModel: "magi-2-mapped" });
  assert.deepEqual(extractUsage(mapped.ctx), { duration: 5, resolution: "1080p" });

  for (const duration of [0, -2, 1.5, "5", true, 3601, null, undefined]) {
    const body = baseBody();
    if (duration === undefined) delete body.duration;
    else body.duration = duration;
    assert.throws(() => extractUsage({ requestBody: body, usagePurpose: "facts" }), /duration/);
  }

  assert.deepEqual(extractUsage({ ...build(baseBody()).ctx, usagePurpose: "billing_ratios" }), { duration: 5 });
  const auto = build({ ...baseBody(), duration: -1 });
  assert.deepEqual(extractUsage({ ...auto.ctx, usagePurpose: "billing_ratios" }), { duration: 30 });
});

test("终态结算计量：succeeded 的 output.duration/resolution，其他状态清空", () => {
  const complete = (output) => extractUsageOnComplete({}, { status: "SUCCESS" }, { status: "succeeded", output });

  assert.deepEqual(complete({ duration: 6, resolution: "1080p" }), { duration: 6, resolution: "1080p" });
  assert.deepEqual(complete({ duration: 3600, resolution: "1080p" }), { duration: 3600, resolution: "1080p" });
  assert.deepEqual(complete({ duration: 8 }), { duration: 8 });
  assert.deepEqual(complete({ resolution: "1080p" }), { resolution: "1080p" });
  assert.deepEqual(complete({ duration: 6.04 }), {});
  assert.deepEqual(complete({ duration: 6.04, resolution: "1080p" }), { resolution: "1080p" });
  assert.deepEqual(complete({ duration: 0 }), {});
  assert.deepEqual(complete({ duration: -1 }), {});
  assert.deepEqual(complete({ duration: -5 }), {});
  assert.deepEqual(complete({ duration: 3601 }), {});
  assert.deepEqual(complete({ duration: "6" }), {});
  assert.deepEqual(complete({ duration: null }), {});
  assert.deepEqual(complete({ duration: Number.NaN }), {});
  assert.deepEqual(complete({ duration: Number.POSITIVE_INFINITY }), {});
  assert.deepEqual(complete({ duration: 6, resolution: "720p" }), { duration: 6 });
  assert.deepEqual(complete({ duration: 6, resolution: "4k" }), { duration: 6 });
  assert.deepEqual(complete({ duration: 6, resolution: null }), { duration: 6 });
  assert.deepEqual(complete({ duration: 6, resolution: "1080P" }), { duration: 6, resolution: "1080p" });

  assert.deepEqual(extractUsageOnComplete({}, { status: "SUCCESS" }, { status: "succeeded" }), {});
  assert.deepEqual(extractUsageOnComplete({}, { status: "SUCCESS" }, { status: "succeeded", output: null }), {});
  for (const status of ["failed", "canceled", "queued", "processing", "SUCCESS", ""]) {
    assert.deepEqual(
      extractUsageOnComplete({}, { status: "FAILURE" }, { status, output: { duration: 6, resolution: "1080p" } }),
      {}
    );
  }
  assert.deepEqual(extractUsageOnComplete({}, {}, null), {});
  assert.deepEqual(extractUsageOnComplete({}, {}, []), {});
  assert.deepEqual(extractUsageOnComplete({}, {}, "text"), {});
});

test("原生 presenter：202/查询响应与任务失败覆盖", () => {
  const created = native.taskCreated({}, { task_id: "123", data: { id: "123" } });
  assert.deepEqual(created, {
    __status: 202,
    __headers: { Location: "/v2/generations/123" },
    __body: { id: "123" },
  });

  const pending = native.taskStatus({}, { task_id: "123", status: "QUEUED", data: { id: "123" } });
  assert.deepEqual(pending, {
    id: "123",
    status: "queued",
    output: null,
    error: null,
    createdAt: null,
    safetyIdentifier: null,
  });

  const upstream = {
    id: "987654321",
    status: "succeeded",
    output: { videoUrl: "https://cdn.example.com/v.mp4", duration: 5, resolution: "1080p" },
    error: null,
    createdAt: "2026-12-25T00:00:00Z",
    safetyIdentifier: "trace-123",
  };
  const succeeded = native.taskStatus({}, { task_id: "123", status: "SUCCESS", data: upstream });
  assert.equal(succeeded.id, "123");
  assert.equal(succeeded.status, "succeeded");
  assert.deepEqual(succeeded.output, upstream.output);
  assert.equal(succeeded.error, null);
  assert.equal(succeeded.createdAt, upstream.createdAt);
  assert.equal(succeeded.safetyIdentifier, upstream.safetyIdentifier);

  const failed = native.taskStatus(
    {},
    { task_id: "123", status: "FAILURE", fail_reason: "poll timeout", data: { status: "processing" } }
  );
  assert.equal(failed.status, "failed");
  assert.deepEqual(failed.error, { code: "task_failed", message: "poll timeout" });
});

test("保留素材与时长，隐藏嵌套商业字段，地址只来自渠道", () => {
  const output = { videoUrl: "https://cdn.example/a.mp4", duration: 5, frameRate: 24 };
  const data = { status: "succeeded", output: { ...output, price: 99, extra: { unitPrice: 1 } } };
  const rendered = native.taskStatus({}, { status: "SUCCESS", task_id: "test", data });
  assert.deepEqual(rendered.output, { ...output, extra: {} });
  assert.equal(data.output.price, 99);
  assert.throws(() => buildQueryRequest({ taskId: "test", baseUrl: "" }), /channel base URL/);
  const query = buildQueryRequest({ taskId: "42", baseUrl: BASE_URL + "/" });
  assert.equal(query.url, BASE_URL + "/v2/generations/42");
});

test("单独配置渠道出站名，不改变对客型号、任务 ID 和自动时长结算", () => {
  const body = { ...baseBody(), duration: -1 };
  const { ctx, descriptor } = build(body, { upstreamModel: "example-wire", baseUrl: BASE_URL + "/" });
  assert.equal(descriptor.url, BASE_URL + "/v2/generations");
  assert.equal(descriptor.body.model, "example-wire");
  assert.equal(body.model, "magi-2");
  assert.deepEqual(extractUsage(ctx), { duration: 30, resolution: "1080p" });
  const receipt = parseSubmitResponse(ctx, { statusCode: 202, body: { id: "9223372036854775807" } });
  assert.equal(buildQueryRequest({ ...ctx, taskId: receipt.taskId }).url, BASE_URL + "/v2/generations/9223372036854775807");
  const output = { videoUrl: "https://cdn.example/out", duration: 8, resolution: "1080p" };
  const data = { status: "succeeded", output: { ...output, billing: { amount: 1 }, quota: 1 } };
  const result = parseTaskResult(ctx, data);
  assert.equal(result.status, "SUCCESS");
  assert.deepEqual(extractUsageOnComplete(ctx, result, data), { duration: 8, resolution: "1080p" });
  assert.deepEqual(native.taskStatus({}, { task_id: "job", data }).output, output);
  for (const taskId of ["", "../x", "42?test", "9223372036854775808"]) {
    assert.throws(() => buildQueryRequest({ ...ctx, taskId }), /positive int64/);
  }
});
