import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';

async function load(path) {
  return import('data:text/javascript;base64,' + readFileSync(new URL(path, import.meta.url)).toString('base64'));
}
const plugin = await load('./plugin.js');
const original = await load('../../plugins/tasks/kling/plugin.js');
const url = 'https://cdn.example/video.mp4?signature=example&key=example';
const fixture = () => ({
  code: 0, message: '', request_id: 'request-example',
  _allocations: [], actual_balance: 0, actual_gift: 91,
  actual_original_price: 92, actual_subsidy: 0, allocations: [], future_cost: 93,
  data: [{ id: 'private-id', status: 'succeeded', message: '', create_time: 1000, update_time: 2000, external_id: 'client-id',
    billing: [{ amount: '91.0000', charge_type: 'cash', cash_type: 'balance', currency: 'TEST', list_price: '3', secret: 'cost' }],
    final_unit_deduction: 3, platform_deduction: 3, task_status: 'succeed', task_result: { videos: [{ url }] },
    outputs: [{ type: 'video', id: 'video-id', duration: '3.041', url, watermark_url: url, secret: 'cost' }],
    usage: { input_duration: '0', output_duration: '3', secret: 'cost' }, future_cost: 91,
  }],
});
const task = data => ({ task_id: 'task_public', status: 'SUCCESS', created_at: 1, updated_at: 2, data });

test('query exposes media and usage without returning billing or mutating the snapshot', () => {
  const raw = fixture();
  const before = structuredClone(raw);
  const result = plugin.native.kling4Tasks({}, task(raw));
  const expected = {
    code: 0, message: '', request_id: 'request-example', data: [{
      id: 'task_public', status: 'succeeded', message: '', create_time: 1000, update_time: 2000, external_id: 'client-id',
      outputs: [{ type: 'video', id: 'video-id', url, watermark_url: url, duration: '3.041' }],
      usage: { input_duration: '0', output_duration: '3' },
    }],
  };
  assert.deepEqual(result, expected);
  assert.deepEqual(raw, before);
  assert.deepEqual(plugin.native.kling4Tasks({}, task({ ...raw, data: raw.data[0] })), expected);
  assert.equal('billing' in result.data[0], false);
  result.data[0].outputs[0].url = 'changed';
  assert.deepEqual(raw, before);
});

test('create reply filters the same fields while retaining an object data envelope', () => {
  const raw = fixture();
  const created = { ...raw, data: raw.data[0] };
  const before = structuredClone(created);
  const result = plugin.native.kling4Created({}, task(created));
  const query = plugin.native.kling4Tasks({}, task(raw));
  assert.deepEqual(result, { ...query, data: query.data[0] });
  assert.deepEqual(created, before);
});

test('all documented output types and nested element fields are projected', () => {
  const data = { data: [{ status: 'succeeded', outputs: [
    { type: 'image', url, group_id: 'group', secret: 1 },
    { type: 'audio', id: 'audio', mp3_url: url, wav_url: url, mp3_duration: '3', wav_duration: '3', secret: 1 },
    { type: 'voice', id: 'voice', name: 'name', url, owned_by: 'kling', status: 'succeeded', secret: 1 },
    { type: 'element', id: 'element', name: 'name', description: '', element_type: 'multi_image_elements', owned_by: 'kling', status: 'succeeded', secret: 1,
      references: [{ type: 'voice', role: 'refer', url, id: 'voice', name: 'name', owned_by: 'kling', secret: 1 }],
      tags: [{ id: 1, name: 'tag', description: '', secret: 1 }] },
  ] }] };
  const expected = structuredClone(data.data[0].outputs);
  for (const output of expected) {
    delete output.secret;
    for (const item of [...(output.references || []), ...(output.tags || [])]) delete item.secret;
  }
  assert.deepEqual(plugin.native.kling4Tasks({}, task(data)).data[0].outputs, expected);
});

test('pricing is absent even for null or zero values', () => {
  for (const price of [undefined, null, '', '0', 0, '3.0000']) {
    const raw = fixture();
    const item = raw.data[0].billing[0];
    delete item.list_price;
    if (price !== undefined) item.list_price = price;
    const result = plugin.native.kling4Tasks({}, task(raw)).data[0];
    assert.equal('billing' in result, false);
  }
});

test('pending, failed and absent snapshots keep status and gateway failure behavior', () => {
  for (const status of ['submitted', 'processing', 'failed']) {
    const raw = fixture(); raw.data[0].status = status;
    const output = plugin.native.kling4Tasks({}, task(raw));
    assert.equal(output.data[0].status, status);
    assert.equal(output.future_cost, undefined);
    assert.equal(output.data[0].future_cost, undefined);
  }
  const failed = { ...task(fixture()), status: 'FAILURE', fail_reason: 'poll failed' };
  assert.equal(plugin.native.kling4Tasks({}, failed).data[0].message, 'poll failed');
  assert.equal(plugin.native.kling4Tasks({}, failed).data[0].status, 'failed');
  assert.deepEqual(plugin.native.kling4Tasks({}, task(null)).data, [{ id: 'task_public', status: 'succeeded', create_time: 1000, update_time: 2000 }]);
});

test('completion billing still uses raw list price and is unchanged by rendering', () => {
  const raw = fixture();
  const ctx = { taskId: 'private-id', state: { resolution: '1080p' } };
  const before = original.extractUsageOnComplete(ctx, {}, raw);
  assert.deepEqual(before, { units: 3 });
  assert.deepEqual(plugin.extractUsageOnComplete(ctx, {}, raw), before);
  plugin.native.kling4Tasks({}, task(raw));
  assert.deepEqual(plugin.extractUsageOnComplete(ctx, {}, raw), before);
  assert.equal(raw.data[0].billing[0].amount, '91.0000');
  assert.deepEqual(plugin.parseTaskResult(ctx, raw), original.parseTaskResult(ctx, raw));
});

test('legacy Kling native and OpenAI video renderers remain unchanged', () => {
  const legacy = task({ code: 0, data: { task_id: 'private-id', task_status: 'succeed', task_result: { videos: [{ url, duration: '3' }] } } });
  for (const name of ['taskCreated', 'taskStatus']) assert.deepEqual(plugin.native[name]({}, legacy), original.native[name]({}, legacy));
  for (const value of [legacy, task(fixture())]) {
    assert.deepEqual(plugin.protocols.openai_video.render({}, value), original.protocols.openai_video.render({}, value));
  }
});

// Channel mapping affects the outgoing ID only.

const originUrl = 'https://site1.example.invalid';
const driver = (model, requestBody, extra) => Object.assign({
  model, upstreamModel: model, requestBody, apiKey: 'test-key', baseUrl: originUrl,
  upstream: { kind: 'vendor' }, action: 'text_to_video', requestHeaders: {}, files: [], publicTaskId: 'public',
}, extra || {});
// The client keeps asking for kling-4.0; the channel maps it upstream.
const mapped = (requestBody, baseUrl) => driver('kling-4.0', requestBody, {
  upstreamModel: 'example-wire-40',
  baseUrl: baseUrl || originUrl,
});

test('4.0 routes remain and 4.5 only declares public model paths', () => {
  assert.equal(plugin.meta.author.name, 'zshenghai');
  assert.deepEqual(plugin.meta.models, [...original.meta.models, 'kling-4.5-preview']);
  assert.deepEqual(plugin.meta.routes, [
    ...original.meta.routes,
    { method: 'POST', path: '/text-to-video/kling-4.5-preview', type: 'submit', action: 'text_to_video', decode: 'kling45TextToVideo', render: 'kling4Created' },
    { method: 'POST', path: '/image-to-video/kling-4.5-preview', type: 'submit', action: 'image_to_video', decode: 'kling45ImageToVideo', render: 'kling4Created' },
    { method: 'POST', path: '/draft-to-video/kling-4.5-preview', type: 'submit', action: 'draft_to_video', decode: 'kling45DraftToVideo', render: 'kling4Created' },
  ]);
  assert.deepEqual(plugin.meta.usageSchema, original.meta.usageSchema);
  assert.deepEqual(plugin.meta.usageProfiles.map(profile => profile.models), [['kling-4.5-preview']]);
  assert.deepEqual(Object.keys(plugin.meta.usageProfiles[0].schema), ['seconds', 'resolution']);
  // A channel alias is not a declared route: the native path stays kling-4.0.
  assert.equal(plugin.meta.routes.some(route => route.path.includes('example-wire')), false);
  assert.equal(plugin.meta.models.includes('kling-4.5-preview'), true);
});

test('the mapped upstream id still reads as Kling 4.0', () => {
  const body = plugin.buildSubmitRequest(mapped({ model: 'kling-4.0', prompt: 'p', duration: 5 }));
  assert.equal(body.url, originUrl + '/text-to-video/example-wire-40');
  assert.equal(body.method, 'POST');
  assert.equal(body.action, 'text_to_video');
  // The 4.0 wire format, not the earlier API's model_name body.
  assert.deepEqual(body.body, { prompt: 'p', settings: { duration: 5 } });
  const image = plugin.buildSubmitRequest(mapped({ model: 'kling-4.0', prompt: 'p', image: 'https://example.com/a.png', duration: 5 }));
  assert.equal(image.url, originUrl + '/image-to-video/example-wire-40');
  assert.deepEqual(image.body.contents.map(item => item.type), ['prompt', 'first_frame']);
  // The plain id keeps its own URL and body.
  assert.equal(plugin.buildSubmitRequest(driver('kling-4.0', { model: 'kling-4.0', prompt: 'p' })).url, originUrl + '/text-to-video/kling-4.0');
});

test('both upstream ids take Kling 4.0\'s whole 3-30 second range', () => {
  for (const upstream of ['kling-4.0', 'example-wire-40']) {
    const ctx = body => driver('kling-4.0', body, { upstreamModel: upstream });
    for (const duration of [3, 5, 10, 15, 20, 30]) {
      assert.equal(plugin.buildSubmitRequest(ctx({ model: 'kling-4.0', prompt: 'p', duration })).body.settings.duration, duration, upstream + ' ' + duration);
    }
    assert.throws(() => plugin.buildSubmitRequest(ctx({ model: 'kling-4.0', prompt: 'p', duration: 31 })), /from 3 to 30/);
    assert.throws(() => plugin.buildSubmitRequest(ctx({ model: 'kling-4.0', prompt: 'p', duration: 2 })), /from 3 to 30/);
  }
  // A native body is held to the same range before it is sent.
  for (const duration of [30, 31]) {
    const native = { body: { kind: 'json', value: { prompt: 'p', settings: { duration } } } };
    if (duration === 31) assert.throws(() => plugin.native.kling4TextToVideo(native), /from 3 to 30/);
    else assert.doesNotThrow(() => plugin.native.kling4TextToVideo(native));
  }
});

test('units are unchanged by the mapping on both ids', () => {
  const text = { model: 'kling-4.0', prompt: 'p', duration: 10, size: '1920x1080' };
  assert.deepEqual(plugin.extractUsage(mapped(text)), plugin.extractUsage(driver('kling-4.0', text)));
  assert.deepEqual(plugin.extractUsage(mapped(text)), { units: 15 });
  // Without a duration the longest output is reserved, on both ids.
  assert.deepEqual(plugin.extractUsage(mapped({ model: 'kling-4.0', prompt: 'p' })), { units: 45 });
  assert.deepEqual(plugin.extractUsage(driver('kling-4.0', { model: 'kling-4.0', prompt: 'p' })), { units: 45 });
  // With an input video the output twice is reserved, not the longest input.
  const native = { model: 'kling-4.0', vendorBody: { contents: [{ type: 'base_video', url: 'https://example.com/v.mp4' }], settings: { duration: 10 } }, endpoint: 'omni-video' };
  assert.deepEqual(plugin.extractUsage(mapped(native)), { units: 0.9 * 20 });
  // 720p without video input uses the standard 720p units.
  assert.deepEqual(plugin.extractUsage(mapped({ model: 'kling-4.0', prompt: 'p', duration: 5, size: '1280x720' })), { units: 5 });
});

test('settlement takes the whole seconds Kling bills when a gateway omits the cash deduction', () => {
  const reply = (output, input, media, billing) => ({
    code: 0,
    data: [{ id: 'private-id', status: 'succeeded', usage: { output_duration: output, input_duration: input },
      outputs: [{ type: 'video', url, duration: media }], ...(billing === undefined ? {} : { billing }) }],
  });
  const ctx = { taskId: 'private-id', state: { resolution: '1080p' } };
  // 5 billed seconds, not the 5.041 s media duration.
  assert.deepEqual(plugin.extractUsageOnComplete(ctx, {}, reply('5', '0', '5.041')), { units: 7.5 });
  // An input video longer than the output bills input plus output.
  assert.deepEqual(plugin.extractUsageOnComplete(ctx, {}, reply('5', '7', '5.041')), { units: 12 * 0.9 });
  // The cash deduction, when a gateway reports one, still wins and is unchanged.
  assert.deepEqual(plugin.extractUsageOnComplete(ctx, {}, fixture()), { units: 3 });
  // A reply that reports no usage falls back to the media duration.
  assert.deepEqual(plugin.extractUsageOnComplete(ctx, {}, reply(undefined, undefined, '5.041')), { units: 1.5 * 5 });
});

test('a task polls the gateway that took it, at that gateway\'s own URL', () => {
  const state = { resolution: '1080p' };
  assert.deepEqual(
    plugin.buildQueryRequest({ taskId: 'task-1', state, baseUrl: 'https://site2.example.invalid/kling', upstream: { kind: 'vendor' }, apiKey: 'ak_example' }).url,
    'https://site2.example.invalid/kling/tasks?task_ids=task-1',
  );
  assert.deepEqual(
    plugin.buildQueryRequest({ taskId: 'task-1', state, baseUrl: originUrl, upstream: { kind: 'vendor' }, apiKey: 'test-key' }).url,
    originUrl + '/tasks?task_ids=task-1',
  );
});

test('a submit records the resolution and the video input its settlement reads back', () => {
  const created = plugin.parseSubmitResponse(mapped({ model: 'kling-4.0', prompt: 'p', size: '1280x720', duration: 5 }), { body: { code: 0, data: { id: 'private-id' } } });
  assert.deepEqual(created.state, { resolution: '720p', video_input: false });
  assert.deepEqual(plugin.parseSubmitResponse(driver('kling-4.0', { model: 'kling-4.0', prompt: 'p' }), { body: { code: 0, data: { id: 'private-id' } } }).state,
    { resolution: '1080p', video_input: false });
  // An image, first frame included, is not a video input; each video type is.
  const stateOf = vendorBody => plugin.parseSubmitResponse(
    driver('kling-4.0', { model: 'kling-4.0', vendorBody, endpoint: 'omni-video' }, { upstreamModel: 'example-wire-40' }),
    { body: { code: 0, data: { id: 'private-id' } } },
  ).state.video_input;
  assert.equal(stateOf({ contents: [{ type: 'prompt', text: 'p' }, { type: 'first_frame', url: 'https://example.com/a.png' }] }), false);
  assert.equal(stateOf({ contents: [{ type: 'refer_image', url: 'https://example.com/a.png' }, { type: 'last_frame', url: 'https://example.com/b.png' }] }), false);
  for (const type of ['feature_video', 'base_video', 'element']) {
    assert.equal(stateOf({ contents: [{ type: 'prompt', text: 'p' }, { type, url: 'https://example.com/v.mp4' }] }), true, type);
  }
});

// The official Kling 4.0 table: 720p no video 1.0/s, 1080p 1.5/s; with a video
// 0.6 and 0.9 per billed second, where the billed total is twice the output, or
// input plus output when the input is longer.
test('the reservation and the settlement follow the official 4.0 table on every path', () => {
  const reply = (output, input) => ({
    code: 0,
    data: [{ id: 'private-id', status: 'succeeded', usage: { output_duration: output, input_duration: input }, outputs: [{ type: 'video', url, duration: output }] }],
  });
  const settle = (resolution, videoInput, output, input) =>
    plugin.extractUsageOnComplete({ taskId: 'private-id', state: { resolution, video_input: videoInput } }, {}, reply(output, input));
  // A video input only arrives in a native body; a text or image request goes
  // through the host protocol's size and duration.
  const reserve = (resolution, contents, duration) => {
    if (contents) {
      return plugin.extractUsage(driver('kling-4.0', { model: 'kling-4.0', vendorBody: { contents, settings: { resolution, duration } }, endpoint: 'omni-video' }, { upstreamModel: 'example-wire-40' }));
    }
    return plugin.extractUsage(driver('kling-4.0', { model: 'kling-4.0', prompt: 'p', size: resolution === '720p' ? '1280x720' : '1920x1080', duration }, { upstreamModel: 'example-wire-40' }));
  };

  // No video input: the output alone, at the resolution's rate. A gateway that
  // omits usage.input_duration still reads as text or image only.
  assert.deepEqual(settle('720p', false, '10', '0'), { units: 10 });
  assert.deepEqual(settle('1080p', false, '10', '0'), { units: 15 });
  assert.deepEqual(settle('1080p', false, '10', undefined), { units: 15 });
  assert.deepEqual(reserve('720p', null, 10), { units: 10 });
  assert.deepEqual(reserve('1080p', null, 10), { units: 15 });

  // With a video input the state settles what the reply does not report: twice
  // the output for either resolution.
  assert.deepEqual(settle('720p', true, '10', '0'), { units: 12 });
  assert.deepEqual(settle('720p', true, '10', undefined), { units: 12 });
  assert.deepEqual(settle('1080p', true, '10', undefined), { units: 18 });
  // When Kling reports a longer input, both lengths are billed.
  const near = (facts, expected) => assert.ok(Math.abs(facts.units - expected) < 1e-9, facts.units + ' != ' + expected);
  near(settle('720p', true, '5', '7'), 0.6 * 12);
  near(settle('1080p', true, '5', '7'), 0.9 * 12);
  assert.deepEqual(settle('720p', true, '10', '6'), { units: 12 });
  // A task created before the state carried the flag keeps the old reading.
  assert.deepEqual(plugin.extractUsageOnComplete({ taskId: 'private-id', state: { resolution: '1080p' } }, {}, reply('10', '0')), { units: 15 });

  // The reservation matches what settlement will charge: output twice, not the
  // longest input.
  const video = [{ type: 'feature_video', url: 'https://example.com/v.mp4' }];
  assert.deepEqual(reserve('720p', video, 10), { units: 12 });
  assert.deepEqual(reserve('1080p', video, 10), { units: 18 });
  assert.deepEqual(reserve('720p', video, 5), { units: 6 });
  // Without a duration the longest output is still reserved twice over.
  assert.deepEqual(plugin.extractUsage(driver('kling-4.0', { model: 'kling-4.0', vendorBody: { contents: video, settings: { resolution: '720p' } }, endpoint: 'omni-video' })), { units: 36 });
  // Without a resolution Kling's default, 1080p, is the one reserved.
  assert.deepEqual(plugin.extractUsage(driver('kling-4.0', { model: 'kling-4.0', vendorBody: { contents: video }, endpoint: 'omni-video' })), { units: 54 });
});

// Kling 4.5 Preview

const preview = 'kling-4.5-preview';
const driver45 = (requestBody, extra) => driver(preview, requestBody, Object.assign({ upstreamModel: preview, action: 'text_to_video' }, extra || {}));
const native45 = value => ({ body: { kind: 'json', value } });

// The official examples (kling.ai/document-api/api/video/4-5-preview): 4.5 keeps
// the 4.0 wire family and its endpoints name the model in the path.
test('4.5 native routes forward the official body untouched at the upstream model', () => {
  const official = { prompt: '一滴水落在浅盘', settings: { duration: 5, resolution: '1080p', aspect_ratio: '16:9' }, options: { watermark_info: { enabled: false } } };
  const text = plugin.native.kling45TextToVideo(native45(official));
  assert.equal(text.model, preview);
  const built = plugin.buildSubmitRequest(driver45(text.requestBody));
  assert.equal(built.url, originUrl + '/text-to-video/' + preview);
  assert.equal(built.action, 'text_to_video');
  assert.deepEqual(built.body, official);

  const imageBody = { contents: [
    { type: 'prompt', text: '电影级写实' },
    { type: 'first_frame', url: 'https://example.com/a.jpg', id: 'image_1' },
    { type: 'last_frame', url: 'https://example.com/b.png', id: 'image_3' },
  ], settings: { resolution: '480p', duration: 10 }, options: { callback_url: undefined, watermark_info: { enabled: false } } };
  const image = plugin.native.kling45ImageToVideo(native45(imageBody));
  const builtImage = plugin.buildSubmitRequest(driver45(image.requestBody, { action: 'image_to_video' }));
  assert.equal(builtImage.url, originUrl + '/image-to-video/' + preview);
  assert.equal(builtImage.action, 'image_to_video');
  assert.deepEqual(builtImage.body, imageBody);

  // A dotted upstream spelling is the same family; the URL follows the model
  // the channel maps to.
  const dotted = plugin.buildSubmitRequest(driver(preview, text.requestBody, { upstreamModel: 'kling-4.5-preview' }));
  assert.equal(dotted.url, originUrl + '/text-to-video/kling-4.5-preview');
  assert.deepEqual(plugin.extractUsage(driver(preview, text.requestBody, { upstreamModel: 'kling-4.5-preview' })), { seconds: 5, resolution: '1080P' });
});

test('4.5 native endpoints retain their contract under channel mapping', () => {
  const official = { prompt: 'p', settings: { duration: 5, resolution: '1080p', aspect_ratio: '16:9' } };
  const decoded = plugin.native.kling45TextToVideo(native45(official));
  assert.equal(decoded.model, 'kling-4.5-preview');
  // Use a synthetic mapped ID.
  const mapped = plugin.buildSubmitRequest(driver('kling-4.5-preview', decoded.requestBody, { upstreamModel: 'example-wire-45' }));
  assert.equal(mapped.url, originUrl + '/text-to-video/example-wire-45');
  assert.equal(mapped.action, 'text_to_video');
  assert.deepEqual(mapped.body, official);
  assert.deepEqual(plugin.extractUsage(driver('kling-4.5-preview', decoded.requestBody, { upstreamModel: 'example-wire-45' })), { seconds: 5, resolution: '1080P' });
  // Without a mapping the dotted id is the upstream id too (Kling's own path).
  const direct = plugin.buildSubmitRequest(driver('kling-4.5-preview', decoded.requestBody, { upstreamModel: 'kling-4.5-preview' }));
  assert.equal(direct.url, originUrl + '/text-to-video/kling-4.5-preview');
  // Image and draft requests follow the same mapping.
  const image = plugin.native.kling45ImageToVideo(native45({ contents: [{ type: 'first_frame', url: 'https://example.com/a.png' }], settings: { resolution: '480p', duration: 10 } }));
  assert.equal(plugin.buildSubmitRequest(driver('kling-4.5-preview', image.requestBody, { upstreamModel: 'example-wire-45' })).url, originUrl + '/image-to-video/example-wire-45');
  const draft = plugin.native.kling45DraftToVideo(native45({ draft_id: 'vid-1', settings: { resolution: '1080p' } }));
  assert.equal(draft.model, 'kling-4.5-preview');
  const up = driver('kling-4.5-preview', draft.requestBody, { upstreamModel: 'example-wire-45' });
  assert.equal(plugin.buildSubmitRequest(up).url, originUrl + '/draft-to-video/example-wire-45');
  assert.deepEqual(plugin.extractUsage(up), { seconds: 45, resolution: '1080P' });
  // The request keeps the dotted native spelling for state and settlement.
  const created = plugin.parseSubmitResponse(up, { body: { code: 0, data: { id: 'private-id' } } });
  assert.deepEqual(created.state, { resolution: '1080P', kling45: true });
  // Channel mappings keep the validation of the public route.
  assert.throws(() => plugin.native.kling45TextToVideo(native45({ prompt: 'p', settings: { resolution: '720p' } })), /480p or 1080p/);
  assert.throws(() => plugin.native.kling45TextToVideo(native45({ prompt: 'p', settings: { duration: 46 } })), /from 3 to 45/);
});

test('4.5 has no omni route; its three routes are declared for the preview id only', () => {
  const paths = plugin.meta.routes.map(route => route.method + ' ' + route.path);
  for (const model of ['kling-4.5-preview']) {
    for (const path of ['POST /text-to-video/' + model, 'POST /image-to-video/' + model, 'POST /draft-to-video/' + model]) assert.ok(paths.includes(path), path);
    assert.equal(paths.some(path => path.includes('omni-video/' + model)), false);
  }
  for (const name of ['kling45TextToVideo', 'kling45ImageToVideo', 'kling45DraftToVideo']) assert.equal(typeof plugin.native[name], 'function');
});

// Official 4.5: resolution 480p (draft) or 1080p (final); duration 3-45 whole
// seconds, 30 when neither the request nor the prompt names one.
test('4.5 validates the billed settings before reserving, everything else passes', () => {
  for (const duration of [3, 5, 10, 30, 45]) {
    const decoded = plugin.native.kling45TextToVideo(native45({ prompt: 'p', settings: { duration, resolution: '1080p' } }));
    assert.deepEqual(plugin.extractUsage(driver45(decoded.requestBody)), { seconds: duration, resolution: '1080P' });
  }
  for (const bad of [2, 46, 5.5, 'x']) {
    assert.throws(() => plugin.native.kling45TextToVideo(native45({ prompt: 'p', settings: { duration: bad } })), /from 3 to 45/, String(bad));
  }
  for (const bad of ['720p', '4k', '2k', 'hdr']) {
    assert.throws(() => plugin.native.kling45TextToVideo(native45({ prompt: 'p', settings: { resolution: bad } })), /480p or 1080p/, bad);
  }
  // Unknown members reach Kling as written; only callback/external ids are refused.
  const passthrough = { prompt: 'p', contents: [], settings: { resolution: '1080p', prompt_mode: 'precision', duration: 5 }, seed: 7, foo: { bar: 1 } };
  assert.deepEqual(plugin.native.kling45TextToVideo(native45(passthrough)).requestBody.vendorBody, passthrough);
  for (const name of ['callback_url', 'external_task_id']) {
    assert.throws(() => plugin.native.kling45TextToVideo(native45({ prompt: 'p', options: { [name]: 'x' } })), /not supported/, name);
    assert.throws(() => plugin.native.kling45TextToVideo(native45({ prompt: 'p', [name]: 'x' })), /not supported/, name);
  }
});

test('4.5 draft-to-video takes a draft_id at 1080p and refuses anything else', () => {
  const decoded = plugin.native.kling45DraftToVideo(native45({ draft_id: 'vid-1', settings: { resolution: '1080p' }, options: { watermark_info: { enabled: false } } }));
  const ctx = driver45(decoded.requestBody, { action: 'draft_to_video' });
  const built = plugin.buildSubmitRequest(ctx);
  assert.equal(built.url, originUrl + '/draft-to-video/' + preview);
  assert.equal(built.action, 'draft_to_video');
  assert.deepEqual(built.body.settings, { resolution: '1080p' });
  // The draft's own length is unknown until Kling reports usage, so the longest
  // output is reserved at 1080p and settled on what Kling reports.
  assert.deepEqual(plugin.extractUsage(ctx), { seconds: 45, resolution: '1080P' });
  assert.throws(() => plugin.native.kling45DraftToVideo(native45({ settings: { resolution: '1080p' } })), /draft_id is required/);
  assert.throws(() => plugin.native.kling45DraftToVideo(native45({ draft_id: 'vid-1', settings: { resolution: '480p' } })), /1080p for draft-to-video/);
});

test('4.5 bills the whole seconds Kling reports at the request\'s resolution', () => {
  const reply = (output, media) => ({ code: 0, data: [{ id: 'private-id', status: 'succeeded', outputs: [{ type: 'video', id: 'vid-1', url, duration: media }], usage: { input_duration: '0', output_duration: output } }] });
  // 480p draft: billed 480P on the whole 5 seconds, not the 5.041 s media.
  assert.deepEqual(plugin.extractUsageOnComplete({ taskId: 'private-id', state: { kling45: true, resolution: '480P' } }, {}, reply('5', '5.041')), { seconds: 5, resolution: '480P' });
  // 1080p final cut and draft conversion are both billed 1080P.
  assert.deepEqual(plugin.extractUsageOnComplete({ taskId: 'private-id', state: { kling45: true, resolution: '1080P' } }, {}, reply('30', '30.04')), { seconds: 30, resolution: '1080P' });
  // A reply without usage falls back to the rounded media length; no lengths at all keeps the reservation.
  assert.deepEqual(plugin.extractUsageOnComplete({ taskId: 'private-id', state: { kling45: true, resolution: '1080P' } }, {}, reply(undefined, '5.041')), { seconds: 5, resolution: '1080P' });
  assert.equal(plugin.extractUsageOnComplete({ taskId: 'private-id', state: { kling45: true, resolution: '1080P' } }, {}, { code: 0, data: [{ id: 'private-id', status: 'succeeded' }] }), null);
  // Kling's cash billing list price is not a unit count; 4.5 never reads it as units.
  const cash = { code: 0, data: [{ id: 'private-id', status: 'succeeded', billing: [{ charge_type: 'cash', list_price: '7.5', amount: '6' }], outputs: [{ type: 'video', url, duration: '5' }], usage: { output_duration: '5' } }] };
  assert.deepEqual(plugin.extractUsageOnComplete({ taskId: 'private-id', state: { kling45: true, resolution: '1080P' } }, {}, cash), { seconds: 5, resolution: '1080P' });
});

test('4.5 reserves the longest output without a duration and keeps 4.0 reservations apart', () => {
  // No duration: Kling follows the prompt (up to 45 s), so the longest is reserved.
  assert.deepEqual(plugin.extractUsage(driver45(plugin.native.kling45TextToVideo(native45({ prompt: 'p' })).requestBody)), { seconds: 45, resolution: '1080P' });
  assert.deepEqual(plugin.extractUsage(driver45(plugin.native.kling45TextToVideo(native45({ prompt: 'p', settings: { resolution: '480p' } })).requestBody)), { seconds: 45, resolution: '480P' });
  // 4.0 keeps its units facts on the same channel plugin.
  const four = plugin.native.kling4TextToVideo(native45({ prompt: 'p', settings: { resolution: '720p', duration: 10 } }));
  assert.deepEqual(plugin.extractUsage(driver('kling-4.0', four.requestBody, { upstreamModel: 'example-wire-40' })), { units: 10 });
});

test('4.5 state records the resolution for settlement and the /tasks query', () => {
  const decoded = plugin.native.kling45ImageToVideo(native45({ contents: [{ type: 'first_frame', url: 'https://example.com/a.png' }], settings: { resolution: '480p', duration: 10 } }));
  const ctx = driver45(decoded.requestBody, { action: 'image_to_video' });
  const created = plugin.parseSubmitResponse(ctx, { body: { code: 0, data: { id: 'private-id' } } });
  assert.equal(created.taskId, 'private-id');
  assert.deepEqual(created.state, { resolution: '480P', kling45: true });
  assert.equal(plugin.buildQueryRequest({ taskId: 't1', state: created.state, baseUrl: originUrl, upstream: { kind: 'vendor' }, apiKey: 'test-key' }).url, originUrl + '/tasks?task_ids=t1');
  // A 4.0 task's state is untouched.
  const four = plugin.parseSubmitResponse(mapped({ model: 'kling-4.0', prompt: 'p', size: '1280x720' }), { body: { code: 0, data: { id: 'private-id' } } });
  assert.deepEqual(four.state, { resolution: '720p', video_input: false });
  // 4.5 queries and parses through the same /tasks reply shape.
  const reply = { code: 0, data: [{ id: 'private-id', status: 'succeeded', outputs: [{ type: 'video', id: 'vid-1', url, duration: '5.041', expires_at: 1796781696000 }], usage: { output_duration: '5' } }] };
  const parsed = plugin.parseTaskResult({ taskId: 'private-id', state: created.state }, reply);
  assert.equal(parsed.status, 'SUCCESS');
  assert.equal(parsed.url, url);
  const rendered = plugin.native.kling4Tasks({}, { task_id: 't1', status: 'SUCCESS', created_at: 1, updated_at: 2, data: reply });
  assert.deepEqual(rendered.data[0].outputs, [{ type: 'video', id: 'vid-1', url, duration: '5.041', expires_at: 1796781696000 }]);
  assert.deepEqual(rendered.data[0].usage, { output_duration: '5' });
});

// Host protocols: the same 4.5 body is built from /v1/videos, /v1/responses and
// the legacy TaskSubmitReq shape; metadata carries what the host drops.
test('4.5 host protocols build the official body from size, metadata and frames', () => {
  // /v1/videos style raw request: settings come from the top level or metadata.
  const raw = driver45({ model: preview, prompt: 'p', size: '1920x1080', duration: 6 }, { action: 'text_to_video' });
  assert.deepEqual(plugin.buildSubmitRequest(raw).body, { prompt: 'p', settings: { resolution: '1080p', duration: 6, aspect_ratio: '16:9' } });
  // A small size maps to the 480p draft.
  const draft = driver45({ model: preview, prompt: 'p', size: '854x480', duration: 4 });
  assert.deepEqual(plugin.buildSubmitRequest(draft).body.settings, { resolution: '480p', duration: 4, aspect_ratio: '16:9' });
  assert.deepEqual(plugin.extractUsage(draft), { seconds: 4, resolution: '480P' });
  // Legacy TaskSubmitReq: resolution, ratio and prompt_mode sit in metadata.
  const legacy = driver45({ prompt: 'p', image: 'https://example.com/a.png', duration: 8, metadata: { resolution: '1080p', aspect_ratio: '9:16', prompt_mode: 'director' } });
  const built = plugin.buildSubmitRequest(legacy);
  assert.equal(built.url, originUrl + '/image-to-video/' + preview);
  assert.deepEqual(built.body, { contents: [{ type: 'prompt', text: 'p' }, { type: 'first_frame', url: 'https://example.com/a.png' }], settings: { resolution: '1080p', duration: 8, prompt_mode: 'director' } });
  // First and last frame from the images array, at most two.
  const frames = driver45({ prompt: 'p', images: ['https://example.com/a.png', 'https://example.com/b.png'] });
  assert.deepEqual(plugin.buildSubmitRequest(frames).body.contents.map(item => item.type), ['prompt', 'first_frame', 'last_frame']);
  assert.throws(() => plugin.buildSubmitRequest(driver45({ prompt: 'p', images: ['https://example.com/a.png', 'https://example.com/b.png', 'https://example.com/c.png'] })), /one first frame and one last frame/);
  // A draft_id turns the host request into draft-to-video, dropping the prompt.
  const upscale = driver45({ prompt: 'ignored', metadata: { draft_id: 'vid-1' } });
  const converted = plugin.buildSubmitRequest(upscale);
  assert.equal(converted.url, originUrl + '/draft-to-video/' + preview);
  assert.deepEqual(converted.body, { draft_id: 'vid-1', settings: { resolution: '1080p' } });
  assert.deepEqual(plugin.extractUsage(upscale), { seconds: 45, resolution: '1080P' });
  // Metadata members the conversion does not consume pass through as written.
  const extra = driver45({ model: preview, prompt: 'p', metadata: { resolution: '1080p', seed: 9, camera_control: { pan: 1 } } });
  assert.deepEqual(plugin.buildSubmitRequest(extra).body, { prompt: 'p', settings: { resolution: '1080p' }, seed: 9, camera_control: { pan: 1 } });
});

test('4.5 OpenAI Responses metadata carries no 4.0 mode', () => {
  const ctx = { model: preview, body: { kind: 'json', value: { model: preview, input: 'p', metadata: { resolution: '1080p', duration: 5 } } } };
  const decoded = plugin.protocols.openai_responses.decodeRequest(ctx);
  assert.equal(decoded.requestBody.metadata.mode, undefined);
  const built = plugin.buildSubmitRequest(driver45(decoded.requestBody));
  assert.equal(built.url, originUrl + '/text-to-video/' + preview);
  assert.deepEqual(built.body, { prompt: 'p', settings: { resolution: '1080p', duration: 5 } });
  // 4.0 keeps its default mode on the same path.
  const four = plugin.protocols.openai_responses.decodeRequest({ model: 'kling-4.0', body: { kind: 'json', value: { model: 'kling-4.0', input: 'p' } } });
  assert.equal(four.requestBody.metadata.mode, 'std');
});

test('4.5 draft replies expose the video id and expiry, without stored secrets', () => {
  const reply = { code: 0, data: [{ id: 'private-id', status: 'succeeded', create_time: 10, update_time: 20, outputs: [{ type: 'video', id: 'vid-draft', url, watermark_url: url, duration: '10.02', expires_at: 1796781696000, secret: 'cost' }], usage: { input_duration: '0', output_duration: '10' }, billing: [{ charge_type: 'cash', list_price: '3' }] }] };
  const rendered = plugin.native.kling4Tasks({}, { task_id: 't1', status: 'SUCCESS', created_at: 1, updated_at: 2, data: reply });
  assert.deepEqual(rendered.data[0].outputs, [{ type: 'video', id: 'vid-draft', url, watermark_url: url, duration: '10.02', expires_at: 1796781696000 }]);
  assert.equal(rendered.data[0].outputs[0].secret, undefined);
});

test('legacy native replies omit financial extensions without altering the media or metering', () => {
  const data = { code: 0, actual_original_price: 91, data: { task_id: 'private', billing: { amount: 99 },
    task_result: { videos: [{ url, listPrice: 1 }] }, final_unit_deduction: 4 } };
  const before = structuredClone(data);
  for (const hook of ['taskCreated', 'taskStatus']) {
    const rendered = plugin.native[hook]({}, task(data));
    assert.deepEqual(rendered, { code: 0, data: { task_id: 'task_public', task_result: { videos: [{ url }] } } });
  }
  assert.deepEqual(data, before);
});

test('mapped model must remain inside a single path component', () => {
  for (const upstreamModel of ['../test', 'bad/id', 'x?test', 'x#part', 'x%2Ftest', 'x y', '..']) {
    assert.throws(() => plugin.buildSubmitRequest(driver('kling-4.0', { prompt: 'cat' }, { upstreamModel })), /invalid mapped/);
  }
});

test('changing only a channel mapping keeps host request, metering and query state', () => {
  for (const model of ['kling-4.0', preview]) {
    for (const protocol of ['openai_video', 'openai_responses']) {
      const value = { model, seconds: 5, ...(protocol === 'openai_video' ? { prompt: 'p' } : { input: 'p' }) };
      const decoded = plugin.protocols[protocol].decodeRequest({ model, body: { kind: 'json', value } });
      const base = driver(model, decoded.requestBody);
      const originalReq = plugin.buildSubmitRequest(base);
      const receipt = { body: { code: 0, data: { id: 'private-id' } } };
      const created = plugin.parseSubmitResponse(base, receipt);
      for (const upstreamModel of ['example-wire-a', 'example.b_2']) {
        const ctx = { ...base, upstreamModel };
        assert.deepEqual(plugin.buildSubmitRequest(ctx), { ...originalReq, url: originUrl + '/text-to-video/' + upstreamModel });
        assert.deepEqual(plugin.extractUsage(ctx), plugin.extractUsage(base));
        assert.deepEqual(plugin.parseSubmitResponse(ctx, receipt), created);
        const oldTask = { ...ctx, state: created.state, taskId: created.taskId };
        assert.equal(plugin.buildQueryRequest(oldTask).url, originUrl + '/tasks?task_ids=private-id');
        const result = fixture();
        assert.deepEqual(plugin.extractUsageOnComplete(oldTask, {}, result),
          model === preview ? { seconds: 3, resolution: '1080P' } : { units: 3 });
      }
    }
  }
});

test('reject a mapping across public model families before reserving or submitting', () => {
  for (const [model, upstreamModel] of [['kling-4.0', preview], [preview, 'kling-4.0'], [preview, 'kling-v3']]) {
    const ctx = driver(model, { model, prompt: 'p', duration: 5 }, { upstreamModel });
    assert.throws(() => plugin.extractUsage(ctx), /incompatible/);
    assert.throws(() => plugin.buildSubmitRequest(ctx), /incompatible/);
  }
});

test('an alias resolving to the public preview model keeps its 4.5 metering', () => {
  const model = 'example-client';
  const value = { model, input: 'p', seconds: 5, metadata: { resolution: '480p' } };
  const decoded = plugin.protocols.openai_responses.decodeRequest({ model, body: { kind: 'json', value } });
  const ctx = driver(model, decoded.requestBody, { upstreamModel: preview });
  assert.equal(decoded.model, model);
  assert.deepEqual(plugin.buildSubmitRequest(ctx).body, { prompt: 'p', settings: { resolution: '480p', duration: 5 } });
  assert.deepEqual(plugin.extractUsage(ctx), { seconds: 5, resolution: '480P' });
});

test('nested structured financial fields stay private even in a message', () => {
  const raw = fixture();
  raw.data[0].message = { info: 'ok', bill: { amount: 0 }, nested: [{ listPrice: 1 }] };
  const result = plugin.native.kling4Tasks({}, task(raw));
  assert.deepEqual(result.data[0].message, { info: 'ok', nested: [{}] });
  assert.equal(raw.data[0].message.bill.amount, 0);
});
