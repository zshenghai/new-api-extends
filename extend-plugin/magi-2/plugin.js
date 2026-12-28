// MAGI-2 native video generation:
//   POST /v2/generations
//   GET  /v2/generations/{id}
//
// Meter output duration in seconds from the successful response.
// duration -1 lets the model pick the output length: reserve the documented
// 30-second model maximum at submission and settle on output.duration on
// completion. resolution is always 1080p on the native API.

// Keep in step with relaycommon.MaxTaskDurationSeconds (3600) and the host's
// pluginkit.MaxUsageSeconds cap for second usage facts.
const MAX_DURATION_SECONDS = 3600;
// Documented longest magi-2 output duration, used only for duration -1.
const AUTO_RESERVE_SECONDS = 30;
const MAX_TEXT_CODE_POINTS = 15000;
const MAX_PARTS = 21;
const MAX_REFERENCE_IMAGES = 10;
const MAX_REFERENCE_VIDEOS = 5;
const MAX_REFERENCE_AUDIOS = 5;
const MAX_URL_LENGTH = 8192;
const MAX_SEED = 4294967295;
const MAX_SAFETY_IDENTIFIER_LENGTH = 64;
const INT64_MAX_DECIMAL = "9223372036854775807";
const SUPPORTED_RESOLUTION = "1080p";
const ASPECT_RATIO_PATTERN = /^[1-9][0-9]{0,4}:[1-9][0-9]{0,4}$/;
const SAFETY_IDENTIFIER_PATTERN = /^[\x21-\x7E]{1,64}$/;
const TOP_LEVEL_KEYS = [
  "model",
  "parts",
  "duration",
  "aspectRatio",
  "resolution",
  "enhancePrompt",
  "generateAudio",
  "seed",
  "watermark",
  "safetyIdentifier",
];
const HOST_STATUS_TO_NATIVE = {
  NOT_START: "queued",
  SUBMITTED: "queued",
  QUEUED: "queued",
  IN_PROGRESS: "processing",
  SUCCESS: "succeeded",
  FAILURE: "failed",
};

export const meta = {
  apiVersion: 1,
  author: { name: "zshenghai" },
  key: "magi-2",
  name: "MAGI-2",
  icon: "text:MAGI",
  description: {
    en: "MAGI-2 video generation",
    zh: "MAGI-2 视频生成",
  },
  version: "1.0.2",
  models: ["magi-2"],
  fetchMode: "per_task",
  usageSchema: {
    // Requested output video duration at submission, measured output.duration
    // at completion, in seconds.
    duration: {
      type: "number",
      unit: "second",
      description: { en: "Video generation unit price", zh: "视频生成单价" },
    },
    // The native API accepts only 1080p output.
    resolution: {
      enum: ["1080p"],
      enumLabels: { "1080p": { en: "1080p", zh: "1080p" } },
      description: { en: "Output video resolution", zh: "输出视频分辨率" },
    },
  },
  usageExamples: [
    { label: "1080p · 5s", facts: { duration: 5, resolution: "1080p" } },
    { label: "1080p · auto (30s reserve)", facts: { duration: 30, resolution: "1080p" } },
  ],
  routes: [
    { method: "POST", path: "/v2/generations", type: "submit", decode: "createGeneration", render: "taskCreated" },
    { method: "GET", path: "/v2/generations/:task_id", type: "query", render: "taskStatus" },
  ],
};

function trimmed(value) {
  return String(value || "").trim();
}

function plainObject(value) {
  return value && typeof value === "object" && !Array.isArray(value) ? value : null;
}

function has(object, key) {
  return Object.prototype.hasOwnProperty.call(object, key);
}

// Counts Unicode code points rather than UTF-16 code units.
function codePointLength(text) {
  let count = 0;
  for (let index = 0; index < text.length; index++) {
    const code = text.charCodeAt(index);
    if (code >= 0xd800 && code <= 0xdbff && index + 1 < text.length) {
      const next = text.charCodeAt(index + 1);
      if (next >= 0xdc00 && next <= 0xdfff) index++;
    }
    count++;
  }
  return count;
}

// Positive int64 written as canonical decimal without leading zeros.
function isPositiveInt64(value) {
  if (typeof value !== "string" || !/^[1-9][0-9]*$/.test(value)) return false;
  if (value.length < INT64_MAX_DECIMAL.length) return true;
  if (value.length > INT64_MAX_DECIMAL.length) return false;
  return value <= INT64_MAX_DECIMAL;
}

// Either asset://<positive integer> or a public HTTPS URL without credentials
// or fragment. The vendor checks reachability and public address.
function validateReferenceUrl(value, label) {
  if (typeof value !== "string" || value.length === 0) throw new Error(label + ".url must be a string");
  if (codePointLength(value) > MAX_URL_LENGTH) throw new Error(label + ".url must be at most " + MAX_URL_LENGTH + " characters");
  if (value.indexOf("#") !== -1) throw new Error(label + ".url must not contain a fragment");
  if (value.indexOf("asset://") === 0) {
    if (!/^asset:\/\/[1-9][0-9]*$/.test(value)) throw new Error(label + ".url asset reference must be asset://<positive integer>");
    return value;
  }
  if (!/^https:\/\//i.test(value)) throw new Error(label + ".url must be an asset:// reference or an HTTPS URL");
  if (/[\s\u0000-\u001f\u007f]/.test(value)) throw new Error(label + ".url must be a valid HTTPS URL");
  const rest = value.slice(value.indexOf("://") + 3);
  if (!rest) throw new Error(label + ".url must be a valid HTTPS URL");
  let authorityEnd = rest.length;
  for (let index = 0; index < rest.length; index++) {
    const character = rest[index];
    if (character === "/" || character === "?") {
      authorityEnd = index;
      break;
    }
  }
  const authority = rest.slice(0, authorityEnd);
  if (!authority) throw new Error(label + ".url must be a valid HTTPS URL");
  if (authority.indexOf("@") !== -1) throw new Error(label + ".url must not contain credentials");
  let host = authority;
  if (authority[0] === "[") {
    const close = authority.indexOf("]");
    if (close < 0) throw new Error(label + ".url must be a valid HTTPS URL");
    host = authority.slice(0, close + 1);
    const portPart = authority.slice(close + 1);
    if (portPart) {
      if (!/^:[0-9]{1,5}$/.test(portPart)) throw new Error(label + ".url has an invalid port");
      const port = Number(portPart.slice(1));
      if (port < 1 || port > 65535) throw new Error(label + ".url has an invalid port");
    }
  } else {
    const colon = authority.lastIndexOf(":");
    if (colon !== -1) {
      const portPart = authority.slice(colon + 1);
      if (!/^[0-9]{1,5}$/.test(portPart)) throw new Error(label + ".url has an invalid port");
      const port = Number(portPart);
      if (port < 1 || port > 65535) throw new Error(label + ".url has an invalid port");
      host = authority.slice(0, colon);
      if (host.indexOf(":") !== -1) throw new Error(label + ".url has an invalid host");
    }
    if (!host || host.indexOf("\\") !== -1) throw new Error(label + ".url must be a valid HTTPS URL");
  }
  if (!host || host === "[]") throw new Error(label + ".url must be a valid HTTPS URL");
  return value;
}

function normalizeMediaObject(value, label) {
  const media = plainObject(value);
  if (!media) throw new Error(label + " must be an object");
  if (has(media, "role")) throw new Error("role is not supported");
  for (const key of Object.keys(media)) {
    if (key !== "assetId" && key !== "url") throw new Error("unknown field " + key + " in " + label);
  }
  const hasAssetId = has(media, "assetId");
  const hasUrl = has(media, "url");
  if (hasAssetId && hasUrl) throw new Error(label + " must contain only one of assetId or url");
  if (!hasAssetId && !hasUrl) throw new Error(label + " must contain assetId or url");
  if (hasAssetId) {
    if (!isPositiveInt64(media.assetId)) throw new Error(label + ".assetId must be a positive int64 decimal string");
    return { assetId: media.assetId };
  }
  return { url: validateReferenceUrl(media.url, label) };
}

function normalizeParts(value) {
  if (!Array.isArray(value)) throw new Error("parts must be an array");
  if (value.length < 1 || value.length > MAX_PARTS) throw new Error("parts must contain 1 to " + MAX_PARTS + " items");
  const parts = [];
  const counts = { text: 0, reference_image: 0, reference_video: 0, reference_audio: 0 };
  for (let index = 0; index < value.length; index++) {
    const label = "parts[" + index + "]";
    const part = plainObject(value[index]);
    if (!part) throw new Error(label + " must be an object");
    if (has(part, "role")) throw new Error("role is not supported");
    const type = part.type;
    if (type === "text") {
      for (const key of Object.keys(part)) {
        if (key !== "type" && key !== "text") throw new Error("unknown field " + key + " in " + label);
      }
      if (typeof part.text !== "string") throw new Error(label + ".text must be a string");
      if (!part.text.trim()) throw new Error("text part must not be blank");
      if (codePointLength(part.text) > MAX_TEXT_CODE_POINTS) throw new Error("text part must be at most " + MAX_TEXT_CODE_POINTS + " Unicode code points");
      counts.text++;
      if (counts.text > 1) throw new Error("parts must contain exactly one non-blank text part");
      parts.push({ type: "text", text: part.text });
      continue;
    }
    let mediaKey = "";
    let mediaLimit = 0;
    if (type === "reference_image") {
      mediaKey = "image";
      mediaLimit = MAX_REFERENCE_IMAGES;
    } else if (type === "reference_video") {
      mediaKey = "video";
      mediaLimit = MAX_REFERENCE_VIDEOS;
    } else if (type === "reference_audio") {
      mediaKey = "audio";
      mediaLimit = MAX_REFERENCE_AUDIOS;
    } else {
      throw new Error(label + ".type is not supported: " + String(type == null ? "" : type));
    }
    for (const key of Object.keys(part)) {
      if (key !== "type" && key !== mediaKey) throw new Error("unknown field " + key + " in " + label);
    }
    if (!has(part, mediaKey)) throw new Error(label + "." + mediaKey + " is required");
    const normalizedMedia = normalizeMediaObject(part[mediaKey], label + "." + mediaKey);
    counts[type]++;
    if (counts[type] > mediaLimit) throw new Error("at most " + mediaLimit + " " + type + " parts are allowed");
    const normalizedPart = { type: type };
    normalizedPart[mediaKey] = normalizedMedia;
    parts.push(normalizedPart);
  }
  if (counts.text !== 1) throw new Error("parts must contain exactly one non-blank text part");
  return parts;
}

// Validates the native create body and returns the whitelisted body that is
// sent upstream (apart from the channel-mapped model name). Optional fields
// that were absent stay absent; explicit values are preserved verbatim.
function validateGenerationBody(value) {
  const body = plainObject(value);
  if (!body) throw new Error("request body must be an object");
  for (const key of Object.keys(body)) {
    if (!TOP_LEVEL_KEYS.includes(key)) throw new Error("unknown field: " + key);
  }
  if (!has(body, "model")) throw new Error("model is required");
  if (typeof body.model !== "string" || !trimmed(body.model)) throw new Error("model must be a non-empty string");
  const normalized = { model: trimmed(body.model), parts: normalizeParts(body.parts) };
  if (!has(body, "duration")) throw new Error("duration is required");
  const duration = body.duration;
  if (typeof duration !== "number" || !Number.isInteger(duration)) throw new Error("duration must be an integer");
  if (duration !== -1 && (duration < 1 || duration > MAX_DURATION_SECONDS))
    throw new Error("duration must be -1 or between 1 and " + MAX_DURATION_SECONDS);
  normalized.duration = duration;
  if (!has(body, "aspectRatio")) throw new Error("aspectRatio is required");
  if (typeof body.aspectRatio !== "string") throw new Error("aspectRatio must be a string");
  if (body.aspectRatio !== "adaptive" && !ASPECT_RATIO_PATTERN.test(body.aspectRatio))
    throw new Error("aspectRatio must be adaptive or WIDTH:HEIGHT");
  normalized.aspectRatio = body.aspectRatio;
  if (has(body, "resolution") && body.resolution !== undefined) {
    const resolution = body.resolution;
    if (resolution !== null) {
      if (typeof resolution !== "string") throw new Error("resolution must be 1080p, null, or blank");
      if (resolution.trim() !== "" && resolution !== SUPPORTED_RESOLUTION) throw new Error("resolution must be 1080p");
    }
    normalized.resolution = resolution;
  }
  for (const name of ["enhancePrompt", "generateAudio", "watermark"]) {
    if (!has(body, name) || body[name] === undefined) continue;
    if (typeof body[name] !== "boolean") throw new Error(name + " must be a boolean");
    normalized[name] = body[name];
  }
  if (has(body, "seed") && body.seed !== undefined) {
    const seed = body.seed;
    if (typeof seed !== "number" || !Number.isInteger(seed)) throw new Error("seed must be an integer");
    if (seed !== -1 && (seed < 0 || seed > MAX_SEED)) throw new Error("seed must be -1 or between 0 and " + MAX_SEED);
    normalized.seed = seed;
  }
  if (has(body, "safetyIdentifier") && body.safetyIdentifier !== undefined) {
    const identifier = body.safetyIdentifier;
    if (typeof identifier !== "string" || !SAFETY_IDENTIFIER_PATTERN.test(identifier))
      throw new Error("safetyIdentifier must be 1 to " + MAX_SAFETY_IDENTIFIER_LENGTH + " printable ASCII characters without whitespace");
    normalized.safetyIdentifier = identifier;
  }
  return normalized;
}

function actionForBody(body) {
  let hasImage = false;
  for (const part of body.parts || []) {
    if (!part || typeof part !== "object") continue;
    if (part.type === "reference_video" || part.type === "reference_audio") return "reference_to_video";
    if (part.type === "reference_image") hasImage = true;
  }
  return hasImage ? "image_to_video" : "text_to_video";
}

// The body actually sent upstream, derived from the normalized request body
// with the channel-mapped model. extractUsage reads the same body so usage
// facts cannot diverge from the request the vendor receives.
function forwardedBody(ctx) {
  const body = validateGenerationBody(ctx.requestBody);
  const forwarded = {};
  for (const key of TOP_LEVEL_KEYS) {
    if (has(body, key)) forwarded[key] = body[key];
  }
  forwarded.model = trimmed(ctx.upstreamModel) || body.model;
  return forwarded;
}

function usageResolution(value) {
  if (value === undefined || value === null) return SUPPORTED_RESOLUTION;
  if (typeof value === "string" && (value === SUPPORTED_RESOLUTION || value.trim() === "")) return SUPPORTED_RESOLUTION;
  throw new Error("resolution must be " + SUPPORTED_RESOLUTION);
}

function upstreamErrorSuffix(body) {
  const data = plainObject(body);
  if (!data) return "";
  const error = plainObject(data.error);
  const message = (error && (trimmed(error.message) || trimmed(error.code))) || trimmed(data.message);
  return message ? ": " + message : "";
}

// Keep media and protocol fields intact. Billing reads the unmodified snapshot.
function publicPayload(value) {
  if (Array.isArray(value)) return value.map(publicPayload);
  if (!value || typeof value !== "object") return value;
  const result = {};
  for (const key of Object.keys(value)) {
    const field = key.replace(/([a-z])([A-Z])/g, "$1_$2").toLowerCase();
    if (/(^|_)(billing|bill|price|amount|cost|discount|currency|balance|deduction|allocations?|subsidy|gift|profit|charge|fee|pricing|unit_rate|quota)(_|$)/.test(field)) continue;
    if (key !== "__proto__") result[key] = publicPayload(value[key]);
  }
  return result;
}

export const native = {
  createGeneration: function (ctx) {
    if (!ctx || !ctx.body || ctx.body.kind !== "json") throw new Error("JSON body required");
    const body = validateGenerationBody(ctx.body.value);
    return { kind: "submit", model: body.model, action: actionForBody(body), requestBody: body };
  },
  // The vendor answers 202 with a relative Location and {"id": "..."}.
  taskCreated: function (ctx, task) {
    return {
      __status: 202,
      __headers: { Location: "/v2/generations/" + task.task_id },
      __body: { id: task.task_id },
    };
  },
  // Latest create/query snapshot projected onto the six documented top-level
  // fields. Before the first poll the create snapshot has no status, so the
  // host task status fills it.
  taskStatus: function (ctx, task) {
    const data = plainObject(task.data) || {};
    let status = typeof data.status === "string" && data.status ? data.status : HOST_STATUS_TO_NATIVE[task.status] || "queued";
    let error = data.error !== undefined ? data.error : null;
    if (task.status === "FAILURE" && status !== "failed" && status !== "canceled") {
      status = "failed";
      if (!plainObject(error)) error = { code: "task_failed", message: task.fail_reason || "task failed" };
    }
    return {
      id: task.task_id,
      status: status,
      output: data.output !== undefined ? publicPayload(data.output) : null,
      error: publicPayload(error),
      createdAt: data.createdAt !== undefined ? data.createdAt : null,
      safetyIdentifier: data.safetyIdentifier !== undefined ? data.safetyIdentifier : null,
    };
  },
};

function channelBase(ctx) {
  const base = trimmed(ctx.baseUrl).replace(/\/+$/, "");
  if (!base) throw new Error("channel base URL required");
  return base;
}

export function buildSubmitRequest(ctx) {
  const body = forwardedBody(ctx);
  return {
    url: channelBase(ctx) + "/v2/generations",
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      Accept: "application/json",
      Authorization: "Bearer " + ctx.apiKey,
    },
    body: body,
    action: ctx.action || actionForBody(body),
  };
}

export function parseSubmitResponse(ctx, resp) {
  const response = plainObject(resp) || {};
  const statusCode = typeof response.statusCode === "number" ? response.statusCode : 0;
  if (statusCode && (statusCode < 200 || statusCode >= 300)) {
    throw new Error("upstream returned HTTP " + statusCode + upstreamErrorSuffix(response.body));
  }
  const body = plainObject(response.body);
  if (!body) throw new Error("invalid submit response");
  const id = body.id;
  if (id === undefined || id === null || id === "") throw new Error("response is missing task id");
  if (!isPositiveInt64(id)) throw new Error("task id must be a positive int64 decimal string");
  return { taskId: id, taskData: { id: id } };
}

// Submission facts reserve the requested duration, or the model maximum for
// duration -1. Legacy per-call ratio pricing multiplies the price by positive
// numeric facts, so duration is the only ratio there.
export function extractUsage(ctx) {
  const body = forwardedBody(ctx);
  const duration = body.duration;
  const seconds = duration === -1 ? AUTO_RESERVE_SECONDS : duration;
  if (ctx.usagePurpose === "billing_ratios") return { duration: seconds };
  return { duration: seconds, resolution: usageResolution(body.resolution) };
}

// Completion facts only replace the reservation when the vendor reports a
// bounded positive integer output.duration. Missing or invalid values are
// omitted so the host keeps the reserved facts.
export function extractUsageOnComplete(task, taskResult, body) {
  const data = plainObject(body);
  if (!data || data.status !== "succeeded") return {};
  const output = plainObject(data.output);
  if (!output) return {};
  const facts = {};
  const duration = output.duration;
  if (typeof duration === "number" && Number.isInteger(duration) && duration >= 1 && duration <= MAX_DURATION_SECONDS)
    facts.duration = duration;
  if (typeof output.resolution === "string" && output.resolution.trim().toLowerCase() === SUPPORTED_RESOLUTION)
    facts.resolution = SUPPORTED_RESOLUTION;
  return facts;
}

export function buildQueryRequest(ctx) {
  const base = channelBase(ctx);
  if (!isPositiveInt64(ctx.taskId)) throw new Error("task id must be a positive int64 decimal string");
  return {
    url: base + "/v2/generations/" + ctx.taskId,
    method: "GET",
    headers: {
      Accept: "application/json",
      Authorization: "Bearer " + ctx.apiKey,
    },
  };
}

export function parseTaskResult(ctx, body) {
  const data = plainObject(body);
  if (!data) return { status: "UNKNOWN", reason: "invalid task response" };
  const status = data.status;
  if (status === "queued") return { status: "QUEUED" };
  if (status === "processing") return { status: "IN_PROGRESS" };
  if (status === "succeeded") {
    const result = { status: "SUCCESS" };
    const output = plainObject(data.output);
    const url = output ? trimmed(output.videoUrl) : "";
    if (url) result.url = url;
    return result;
  }
  if (status === "failed" || status === "canceled") {
    const error = plainObject(data.error);
    const reason = (error && (trimmed(error.message) || trimmed(error.code))) || trimmed(status);
    return { status: "FAILURE", reason: reason };
  }
  return { status: "UNKNOWN", reason: "unrecognized status: " + String(status == null ? "" : status) };
}

// Use the original snapshot, including tasks produced by 1.0.0. An invalid
// link must not break the native query when the host enumerates artifacts.
function artifactVideoURL(task) {
  if (task.status !== "SUCCESS") return "";
  const output = task.data && plainObject(task.data.output);
  if (!output || typeof output.videoUrl !== "string") return "";
  const url = output.videoUrl.trim();
  if (!/^https:\/\//i.test(url)) return "";
  try {
    return validateReferenceUrl(url, "output");
  } catch {
    return "";
  }
}

export function listArtifacts(task) {
  return artifactVideoURL(task) ? [{ key: "video", type: "video" }] : [];
}

export function buildContentRequest(ctx) {
  const method = ctx.clientRequest && ctx.clientRequest.method;
  if (ctx.artifactKey !== "video" || (method !== "GET" && method !== "HEAD")) throw new Error("artifact_not_found");
  const url = artifactVideoURL(ctx);
  if (!url) throw new Error("artifact_not_found");
  return { url, method, credentialless: true };
}
