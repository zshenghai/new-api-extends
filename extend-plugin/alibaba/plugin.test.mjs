// Alibaba upload. Synthetic inputs only.
// Run with: node --test plugin.test.mjs
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';

const plugin = await import(
  'data:text/javascript;base64,' + readFileSync(new URL('./plugin.js', import.meta.url)).toString('base64')
);

const base = 'https://site1.example.invalid';
const MODELS = ['happywan', 'happywan-prime'];
const SUBMIT = base + '/api/v1/services/aigc/video-generation/video-synthesis';

// A driver context that sends the vendor body the way a native client would.
const driver = (input, parameters = {}, extra = {}) => ({
  model: 'happywan',
  upstreamModel: 'happywan',
  config: {happywanSplit: true},
  baseUrl: base,
  apiKey: 'offline-placeholder',
  requestBody: { model: 'happywan', metadata: { input, parameters } },
  upstream: { kind: 'vendor' },
  ...extra,
});

test('usage is output seconds, input video seconds and the output tier', () => {
  const schema = plugin.meta.usageProfiles.find(p => p.models.includes('happywan')).schema;
  assert.deepEqual(Object.keys(schema).sort(), ['input_video_seconds', 'resolution', 'seconds']);
  assert.equal(schema.seconds.type, 'number');
  assert.equal(schema.seconds.unit, 'second');
  assert.equal(schema.input_video_seconds.type, 'number');
  assert.equal(schema.input_video_seconds.unit, 'second');
  assert.deepEqual(schema.resolution.enum, ['480P', '720P', '1080P']);
});

for (const model of MODELS) {
  test(`native submit keeps the vendor path, async header and model ${model}`, () => {
    const request = plugin.buildSubmitRequest(
      driver(
        { prompt: '一只小猫' },
        {},
        { model, upstreamModel: model, requestBody: { model, metadata: { input: { prompt: '一只小猫' }, parameters: {} } } }
      )
    );
    assert.equal(request.url, SUBMIT);
    assert.equal(request.method, 'POST');
    assert.equal(request.headers.Authorization, 'Bearer offline-placeholder');
    assert.equal(request.headers['X-DashScope-Async'], 'enable');
    assert.equal(request.headers['Content-Type'], 'application/json');
    assert.deepEqual(request.body, { model, input: { prompt: '一只小猫' } });
    assert.equal(request.action, 'text_to_video');
  });
}

test('a new_api upstream keeps the /ali prefix for submit and query', () => {
  const submit = plugin.buildSubmitRequest(driver({ prompt: 'a cat' }, {}, { upstream: { kind: 'new_api' } }));
  assert.equal(submit.url, base + '/ali/api/v1/services/aigc/video-generation/video-synthesis');
  const query = plugin.buildQueryRequest({ baseUrl: base, apiKey: 'offline-placeholder', taskId: 't-1', upstream: { kind: 'new_api' } });
  assert.equal(query.url, base + '/ali/api/v1/tasks/t-1');
  assert.equal(query.headers.Authorization, 'Bearer offline-placeholder');
});

test('submit reserves output seconds, plus an input clip for a reference video', () => {
  const facts = (input, parameters) => plugin.extractUsage({ ...driver(input, parameters), usagePurpose: 'facts' });
  assert.deepEqual(facts({ prompt: 'a cat' }, {}), { seconds: 45, input_video_seconds: 0, resolution: '1080P' });
  assert.deepEqual(facts({ prompt: 'a cat' }, { duration: 5 }), { seconds: 5, input_video_seconds: 0, resolution: '1080P' });
  assert.deepEqual(facts({ prompt: 'a cat' }, { duration: 30, resolution: '480P' }), { seconds: 30, input_video_seconds: 0, resolution: '480P' });
  assert.deepEqual(facts({ prompt: 'a cat' }, { duration: -1 }), { seconds: 45, input_video_seconds: 0, resolution: '1080P' });
});

test('a reference video reserves an input clip beside the output', () => {
  const input = { prompt: 'dance', media: [{ type: 'reference_video', url: 'https://cdn.example/a.mp4' }] };
  const facts = (parameters) => plugin.extractUsage({ ...driver(input, parameters), usagePurpose: 'facts' });
  assert.deepEqual(facts({ duration: 5 }), { seconds: 5, input_video_seconds: 5, resolution: '1080P' });
  assert.deepEqual(facts({ duration: -1 }), { seconds: 45, input_video_seconds: 45, resolution: '1080P' });
});

test('legacy ratio pricing gets no multipliers', () => {
  assert.equal(plugin.extractUsage({ ...driver({ prompt: 'a cat' }), usagePurpose: 'billing_ratios' }), null);
});

test('media is normalized and every documented cap is enforced', () => {
  const frames = plugin.buildSubmitRequest(
    driver({ prompt: 'x', media: [{ type: 'first_frame', url: 'https://cdn.example/1.png' }, { type: 'last_frame', url: 'https://cdn.example/2.png' }] })
  );
  assert.deepEqual(frames.body.input.media, [
    { type: 'first_frame', url: 'https://cdn.example/1.png' },
    { type: 'last_frame', url: 'https://cdn.example/2.png' },
  ]);
  assert.equal(frames.action, 'image_to_video');

  const reference = plugin.buildSubmitRequest(
    driver({
      prompt: 'x',
      media: [
        { type: 'reference_image', url: 'https://cdn.example/a.png' },
        { type: 'reference_video', url: 'https://cdn.example/b.mp4' },
        { type: 'reference_audio', url: 'https://cdn.example/c.mp3' },
      ],
    })
  );
  assert.equal(reference.action, 'reference_to_video');

  const images = Array.from({ length: 51 }, (_, index) => ({ type: 'reference_image', url: 'https://cdn.example/' + index + '.png' }));
  assert.throws(() => plugin.buildSubmitRequest(driver({ prompt: 'x', media: images })), /at most 50 reference_image/);

  const videos = Array.from({ length: 11 }, (_, index) => ({ type: 'reference_video', url: 'https://cdn.example/' + index + '.mp4' }));
  assert.throws(() => plugin.buildSubmitRequest(driver({ prompt: 'x', media: videos })), /at most 10 reference_video/);

  // The per-kind caps total the documented 70-reference budget.
  const full = Array.from({ length: 50 }, (_, index) => ({ type: 'reference_image', url: 'https://cdn.example/' + index + '.png' }))
    .concat(Array.from({ length: 10 }, (_, index) => ({ type: 'reference_video', url: 'https://cdn.example/' + index + '.mp4' })))
    .concat(Array.from({ length: 10 }, (_, index) => ({ type: 'reference_audio', url: 'https://cdn.example/' + index + '.mp3' })));
  assert.equal(plugin.buildSubmitRequest(driver({ prompt: 'x', media: full })).body.input.media.length, 70);

  assert.throws(
    () => plugin.buildSubmitRequest(driver({ prompt: 'x', media: [{ type: 'reference_image', url: 'https://cdn.example/a.png' }, { type: 'first_frame', url: 'https://cdn.example/f.png' }] })),
    /cannot be combined/
  );
  assert.throws(() => plugin.buildSubmitRequest(driver({ prompt: 'x', media: [{ type: 'reference_clip', url: 'https://cdn.example/a.mp4' }] })), /unsupported media type/);
  assert.throws(() => plugin.buildSubmitRequest(driver({ prompt: 'x', media: [{ type: 'reference_image', url: ' ' }] })), /requires a url/);
  // A last frame alone is a documented mode.
  assert.equal(
    plugin.buildSubmitRequest(driver({ prompt: 'x', media: [{ type: 'last_frame', url: 'https://cdn.example/l.png' }] })).body.input.media[0].type,
    'last_frame'
  );
});

test('request validation rejects what the vendor would reject', () => {
  const throws = (input, parameters, pattern) =>
    assert.throws(() => plugin.buildSubmitRequest(driver(input, parameters)), pattern);

  throws({}, {}, /input.prompt or input.media is required/);
  throws({ prompt: 5 }, {}, /prompt must be a string/);
  throws({ prompt: 'x' }, { duration: 1 }, /duration must be -1 or an integer between 2 and 45/);
  throws({ prompt: 'x' }, { duration: 46 }, /duration must be -1 or an integer/);
  throws({ prompt: 'x' }, { duration: 5.5 }, /duration must be -1 or an integer/);
  throws({ prompt: 'x' }, { resolution: '2K' }, /resolution must be one of/);
  throws({ prompt: 'x' }, { ratio: '2:1' }, /ratio must be one of/);
  throws({ prompt: 'x' }, { output_format: 'avi' }, /output_format must be one of/);
  throws({ prompt: 'x' }, { audio: 'yes' }, /audio must be true or false/);
  throws({ prompt: 'x' }, { seed: 1.5 }, /seed must be an integer/);
  throws({ prompt: 'x', media: [{ type: 'first_frame', url: 'https://cdn.example/f.png' }] }, { reference_task_type: 'reference' }, /require reference_task_type=auto/);
  throws({ prompt: 'x' }, { reference_task_type: 'dance' }, /reference_task_type must be one of/);
});

test('edit and extend follow their documented constraints', () => {
  const video = { type: 'reference_video', url: 'https://cdn.example/a.mp4' };
  const edit = plugin.buildSubmitRequest(driver({ prompt: 'turn to clay', media: [video] }, { reference_task_type: 'edit', duration: -1, ratio: 'adaptive' }));
  assert.deepEqual(edit.body.parameters, { reference_task_type: 'edit', duration: -1, ratio: 'adaptive' });
  assert.equal(edit.action, 'reference_to_video');

  assert.throws(
    () => plugin.buildSubmitRequest(driver({ prompt: 'x', media: [video] }, { reference_task_type: 'edit', duration: 5, ratio: 'adaptive' })),
    /edit requires parameters.duration=-1/
  );
  assert.throws(
    () => plugin.buildSubmitRequest(driver({ prompt: 'x', media: [video] }, { reference_task_type: 'edit', duration: -1, ratio: '16:9' })),
    /edit requires parameters.ratio=adaptive/
  );
  assert.throws(
    () => plugin.buildSubmitRequest(driver({ prompt: 'x', media: [{ type: 'reference_image', url: 'https://cdn.example/a.png' }] }, { reference_task_type: 'edit', duration: -1 })),
    /edit requires a reference_video/
  );
  assert.throws(
    () => plugin.buildSubmitRequest(driver({ prompt: 'x', media: [video, { type: 'reference_audio', url: 'https://cdn.example/a.mp3' }] }, { reference_task_type: 'extend' })),
    /extend accepts reference_video inputs only/
  );
  assert.throws(
    () => plugin.buildSubmitRequest(driver({ prompt: 'x', media: [video] }, { reference_task_type: 'extend', ratio: '16:9' })),
    /extend requires parameters.ratio=adaptive/
  );
});

test('documented parameters are forwarded, including audio/format/last frame', () => {
  const request = plugin.buildSubmitRequest(
    driver(
      { prompt: 'x' },
      { resolution: '720p', ratio: '9:16', duration: 10, audio: false, output_format: 'mov', return_last_frame: true, watermark: true, seed: 42 }
    )
  );
  assert.deepEqual(request.body.parameters, {
    resolution: '720P',
    ratio: '9:16',
    duration: 10,
    audio: false,
    output_format: 'mov',
    return_last_frame: true,
    watermark: true,
    seed: 42,
  });
});

test('unknown members pass through and metadata cannot change the model', () => {
  const request = plugin.buildSubmitRequest(driver({ prompt: 'x', template: 'keep' }, { future_flag: 1 }));
  assert.equal(request.body.input.template, 'keep');
  assert.equal(request.body.parameters.future_flag, 1);
  assert.throws(
    () => plugin.buildSubmitRequest({ ...driver({ prompt: 'x' }), requestBody: { model: 'happywan', metadata: { model: 'happywan-prime', input: { prompt: 'x' }, parameters: {} } } }),
    /can't change model with metadata/
  );
});

test('the oss resolve header is forwarded when the client asks for it', () => {
  const request = plugin.buildSubmitRequest(driver({ prompt: 'x' }, {}, { requestHeaders: { 'X-DashScope-OssResourceResolve': 'enable' } }));
  assert.equal(request.headers['X-DashScope-OssResourceResolve'], 'enable');
  const plain = plugin.buildSubmitRequest(driver({ prompt: 'x' }));
  assert.equal(plain.headers['X-DashScope-OssResourceResolve'], undefined);
});

test('a movie result reports the last frame and format', () => {
  const rendered = plugin.protocols.openai_video.render(
    { protocol: 'openai_video', operation: 'retrieve' },
    {
      task_id: 'task-1',
      status: 'SUCCESS',
      progress: '100%',
      created_at: 1000,
      updated_at: 2000,
      properties: { origin_model_name: 'happywan' },
      data: { output: { task_status: 'SUCCEEDED', video_url: 'https://site2.example.invalid/v.mp4', output_format: 'mov', last_frame_url: 'https://site2.example.invalid/l.jpg' } },
    }
  );
  assert.equal(rendered.id, 'task-1');
  assert.equal(rendered.object, 'video');
  assert.equal(rendered.model, 'happywan');
  assert.equal(rendered.status, 'completed');
  assert.equal(rendered.last_frame_url, 'https://site2.example.invalid/l.jpg');
  assert.equal(rendered.output_format, 'mov');
  assert.equal(rendered.error, undefined);
});

test('compatibility create maps prompt, media roles and parameters', () => {
  const decode = (value) => plugin.protocols.openai_video.decodeRequest({ model: 'happywan', body: { kind: 'json', value } });

  const text = decode({ model: 'happywan', prompt: 'a cat', resolution: '1080P', duration: 5 });
  assert.deepEqual(text.requestBody.metadata.input, { prompt: 'a cat' });
  assert.deepEqual(text.requestBody.metadata.parameters, { resolution: '1080P', duration: 5 });
  assert.equal(text.action, 'text_to_video');
  assert.equal(text.model, 'happywan');

  const single = decode({ model: 'happywan', prompt: 'x', images: ['https://cdn.example/f.png'] });
  assert.deepEqual(single.requestBody.metadata.input.media, [{ type: 'first_frame', url: 'https://cdn.example/f.png' }]);
  assert.equal(single.action, 'image_to_video');

  const two = decode({ model: 'happywan', images: [{ url: 'https://cdn.example/a.png', role: 'first_frame' }, { url: 'https://cdn.example/b.png', role: 'last_frame' }] });
  assert.deepEqual(two.requestBody.metadata.input.media, [
    { type: 'first_frame', url: 'https://cdn.example/a.png' },
    { type: 'last_frame', url: 'https://cdn.example/b.png' },
  ]);

  const reference = decode({
    model: 'happywan',
    prompt: 'x',
    images: ['https://cdn.example/a.png'],
    videos: ['https://cdn.example/v.mp4'],
    audios: [{ url: 'https://cdn.example/a.mp3' }],
    reference_task_type: 'reference',
  });
  assert.deepEqual(reference.requestBody.metadata.input.media, [
    { type: 'reference_image', url: 'https://cdn.example/a.png' },
    { type: 'reference_video', url: 'https://cdn.example/v.mp4' },
    { type: 'reference_audio', url: 'https://cdn.example/a.mp3' },
  ]);
  assert.equal(reference.action, 'reference_to_video');
});

test('compatibility create accepts size, audio aliases and the metadata escape hatch', () => {
  const decode = (value) => plugin.protocols.openai_video.decodeRequest({ model: 'happywan', body: { kind: 'json', value } });
  const sized = decode({ model: 'happywan', prompt: 'x', size: '1280*720', generate_audio: false });
  assert.deepEqual(sized.requestBody.metadata.parameters, { resolution: '720P', ratio: '16:9', audio: false });
  const tier = decode({ model: 'happywan', prompt: 'x', size: '720P', seconds: 6 });
  assert.deepEqual(tier.requestBody.metadata.parameters, { resolution: '720P', duration: 6 });
  const native = decode({ model: 'happywan', metadata: { input: { prompt: 'native' }, parameters: { prompt_extend: false } } });
  assert.deepEqual(native.requestBody.metadata.input, { prompt: 'native' });
  assert.deepEqual(native.requestBody.metadata.parameters, { prompt_extend: false });
});

test('compatibility create rejects invalid bodies', () => {
  const decode = (value) => plugin.protocols.openai_video.decodeRequest({ model: 'happywan', body: { kind: 'json', value } });
  assert.throws(() => decode({ model: 'happywan' }), /input.prompt or input.media is required/);
  assert.throws(() => decode({ model: 'happywan', prompt: 'x', images: 'not-an-array' }), /images must be an array/);
  assert.throws(() => decode({ model: 'happywan', prompt: 'x', images: [{ role: 'first_frame' }] }), /entries require a url/);
  assert.throws(() => decode({ model: 'happywan', prompt: 'x', images: [{}], duration: 5 }), /entries require a url/);
  assert.throws(() => decode({ model: 'happywan', prompt: 'x', images: ['https://cdn.example/a.png'], videos: ['https://cdn.example/v.mp4'], reference_task_type: 'edit', duration: 5 }), /edit requires/);
});

test('multipart create parses fields and rejects uploads', () => {
  const multipart = (fields, files = []) => plugin.protocols.openai_video.decodeRequest({ model: 'happywan', body: { kind: 'multipart', fields, files } });
  const decoded = multipart({
    prompt: ['a cat'],
    duration: ['5'],
    audio: ['false'],
    images: ['["https://cdn.example/a.png"]'],
  });
  assert.deepEqual(decoded.requestBody.metadata.input, { prompt: 'a cat', media: [{ type: 'first_frame', url: 'https://cdn.example/a.png' }] });
  assert.deepEqual(decoded.requestBody.metadata.parameters, { duration: 5, audio: false });
  assert.throws(() => multipart({ prompt: ['a cat'] }, [{ ref: 'request_file:input_reference' }]), /requires media to be URLs/);
  assert.throws(() => multipart({ prompt: ['a cat'], prompt_extra: ['a', 'b'] }), /must be provided once/);
  assert.throws(() => multipart({ prompt: ['a cat'], metadata: ['not-json'] }), /metadata must be a JSON object string/);
});

test('query and result parsing follow the DashScope envelope', () => {
  const ctx = { baseUrl: base, apiKey: 'offline-placeholder', taskId: 'task-1', upstream: { kind: 'vendor' } };
  assert.deepEqual(plugin.buildQueryRequest(ctx), { url: base + '/api/v1/tasks/task-1', method: 'GET', headers: { Authorization: 'Bearer offline-placeholder' } });
  assert.deepEqual(plugin.parseTaskResult(ctx, { output: { task_status: 'PENDING' } }), { status: 'QUEUED' });
  assert.deepEqual(plugin.parseTaskResult(ctx, { output: { task_status: 'RUNNING' } }), { status: 'IN_PROGRESS' });
  assert.deepEqual(plugin.parseTaskResult(ctx, { output: { task_status: 'SUCCEEDED', video_url: 'https://site2.example.invalid/v.mp4' } }), {
    status: 'SUCCESS',
    url: 'https://site2.example.invalid/v.mp4',
  });
  assert.deepEqual(plugin.parseTaskResult(ctx, { output: { task_status: 'FAILED', code: 'InvalidParameter', message: 'bad input' } }), {
    status: 'FAILURE',
    reason: 'task failed, code: InvalidParameter , message: bad input',
  });
  assert.equal(plugin.parseTaskResult(ctx, { output: { task_status: 'UNKNOWN' } }).status, 'FAILURE');
  assert.equal(plugin.parseTaskResult(ctx, { output: { task_status: 'WEIRD' } }).status, 'UNKNOWN');
});

test('native presenters keep the DashScope envelope', () => {
  assert.deepEqual(plugin.native.taskCreated({}, { data: { request_id: 'r', output: { task_id: 't', task_status: 'PENDING' } } }), {
    request_id: 'r',
    output: { task_id: 't', task_status: 'PENDING' },
  });
  const failed = plugin.native.taskStatus({}, {
    task_id: 't',
    status: 'FAILURE',
    fail_reason: 'timeout',
    data: { output: { task_status: 'RUNNING' } },
  });
  assert.deepEqual(failed.output, { task_id: 't', task_status: 'FAILED', code: 'InternalError', message: 'timeout' });
  assert.deepEqual(plugin.native.error({ params: { task_id: 't' } }, { httpStatus: 404 }), {
    __status: 200,
    __body: { request_id: '', output: { task_id: 't', task_status: 'UNKNOWN' } },
  });
  assert.deepEqual(plugin.native.error({}, { httpStatus: 429, message: 'slow down', requestId: 'r' }), { code: 'Throttling', message: 'slow down', request_id: 'r' });
});

test('native create decodes any model but validates its own', () => {
  const native = (value) => plugin.native.createVideoTask({ body: { kind: 'json', value }, path: '/api/v1/services/aigc/video-generation/video-synthesis' });
  const ours = native({ model: 'happywan', input: { prompt: 'x', media: [{ type: 'reference_image', url: 'https://cdn.example/a.png' }] }, parameters: {} });
  assert.equal(ours.kind, 'submit');
  assert.equal(ours.action, 'reference_to_video');
  assert.deepEqual(ours.requestBody, {
    model: 'happywan',
    metadata: { input: { prompt: 'x', media: [{ type: 'reference_image', url: 'https://cdn.example/a.png' }] }, parameters: {} },
  });
  assert.throws(() => native({ model: 'happywan', input: {}, parameters: {} }), /input.prompt or input.media is required/);
  // A body for another plugin on this shared path is decoded, not validated.
  assert.equal(native({ model: 'wan3.0-video', input: {}, parameters: {} }).action, 'text_to_video');
});

test('the legacy task-submit body maps like openai_video', () => {
  // /v1/video/generations reaches the driver without a decoder: the host hands
  // over its own task-submit body (prompt/image(s)/size/duration/seconds).
  const plain = plugin.buildSubmitRequest({
    model: 'happywan',
    upstreamModel: 'happywan',
    config: {happywanSplit: true},
    baseUrl: base,
    apiKey: 'offline-placeholder',
    requestBody: { model: 'happywan', prompt: 'a cat', images: ['https://cdn.example/a.png'], duration: 5, size: '1280*720', metadata: {} },
    upstream: { kind: 'vendor' },
  });
  assert.equal(plain.url, SUBMIT);
  assert.equal(plain.body.model, 'happywan');
  assert.deepEqual(plain.body.input, { prompt: 'a cat', media: [{ type: 'first_frame', url: 'https://cdn.example/a.png' }] });
  assert.deepEqual(plain.body.parameters, { resolution: '720P', ratio: '16:9', duration: 5 });
  assert.equal(plain.action, 'image_to_video');

  const single = plugin.buildSubmitRequest(driver({}, {}, { requestBody: { model: 'happywan', prompt: 'a cat', input_reference: 'https://cdn.example/f.png' } }));
  assert.deepEqual(single.body.input.media, [{ type: 'first_frame', url: 'https://cdn.example/f.png' }]);

  const seconds = plugin.buildSubmitRequest(driver({}, {}, { requestBody: { model: 'happywan', prompt: 'a cat', seconds: '6', size: '1080P' } }));
  assert.deepEqual(seconds.body.parameters, { resolution: '1080P', duration: 6 });

  // The nested metadata shape still wins when a client sends it (native escape hatch).
  const nested = plugin.buildSubmitRequest(
    driver({}, {}, { requestBody: { model: 'happywan', prompt: 'ignored', metadata: { input: { prompt: 'native' }, parameters: { duration: 7 } } } })
  );
  assert.deepEqual(nested.body.input, { prompt: 'native' });
  assert.deepEqual(nested.body.parameters, { duration: 7 });

  assert.throws(
    () => plugin.buildSubmitRequest(driver({}, {}, { requestBody: { model: 'happywan', prompt: 'a cat', input_reference: { __fileRef: 'request_file:input_reference' } } })),
    /requires media to be URLs/,
  );
  // The task-submit body has no prompt requirement of its own: media alone is enough here.
  assert.equal(plugin.buildSubmitRequest(driver({}, {}, { requestBody: { model: 'happywan', images: ['https://cdn.example/a.png'] } })).action, 'image_to_video');
});

test('settlement splits generated and input video seconds', () => {
  const complete = (body) => plugin.extractUsageOnComplete({ upstreamModel: 'happywan', state: {happywanSplit:true} }, {}, body);
  assert.deepEqual(complete({ usage: { duration: 5.0, input_video_duration: 0.0, output_video_duration: 5.0, SR: 720 } }), {
    seconds: 5,
    input_video_seconds: 0,
    resolution: '720P',
  });
  // A reference video: the vendor bills 5.2s of input beside 3.5s of output.
  assert.deepEqual(complete({ usage: { duration: 8.7, input_video_duration: 5.2, output_video_duration: 3.5, SR: 1080 } }), {
    seconds: 3.5,
    input_video_seconds: 5.2,
    resolution: '1080P',
  });
  // Non-integer edit output lengths are billed as the vendor reports them.
  assert.deepEqual(complete({ usage: { duration: 4.8, input_video_duration: 0, output_video_duration: 4.8, SR: 480 } }), {
    seconds: 4.8,
    input_video_seconds: 0,
    resolution: '480P',
  });
  // A missing piece is derived from the vendor's total.
  assert.deepEqual(complete({ usage: { duration: 8, input_video_duration: 5, SR: 720 } }), { seconds: 3, input_video_seconds: 5, resolution: '720P' });
  assert.deepEqual(complete({ usage: { duration: 8, output_video_duration: 3, SR: 720 } }), { seconds: 3, input_video_seconds: 5, resolution: '720P' });
  // Only the total: it is the generated video, no input was billed.
  assert.deepEqual(complete({ usage: { duration: 6, SR: 720 } }), { seconds: 6, input_video_seconds: 0, resolution: '720P' });
  assert.deepEqual(complete({ output: { duration: 6, resolution: '720' } }), { seconds: 6, input_video_seconds: 0, resolution: '720P' });
  // No usable facts keeps the reservation.
  assert.deepEqual(complete({ output: { task_status: 'SUCCEEDED', video_url: 'https://site2.example.invalid/v.mp4' } }), {});
  assert.deepEqual(complete({}), {});
  // Without the output tier the price cannot be chosen, so the reservation stands.
  assert.deepEqual(complete({ usage: { duration: 6 } }), {});
  // A New API gateway wraps the vendor answer once more.
  assert.deepEqual(complete({ data: { task_id: 't', data: { usage: { duration: 8, input_video_duration: 3, output_video_duration: 5, SR: 1080 } } } }), {
    seconds: 5,
    input_video_seconds: 3,
    resolution: '1080P',
  });
  assert.deepEqual(complete({ data: { usage: { duration: 5, SR: 1080 } } }), { seconds: 5, input_video_seconds: 0, resolution: '1080P' });
});

test('artifacts reuse the vendor reply and its video url', () => {
  assert.deepEqual(plugin.listArtifacts({ status: 'SUCCESS', data: { output: { video_url: 'https://site2.example.invalid/v.mp4' } } }), [{ key: 'video', type: 'video' }]);
  assert.deepEqual(plugin.listArtifacts({ status: 'IN_PROGRESS', data: {} }), []);
  assert.deepEqual(
    plugin.buildContentRequest({ data: { output: { video_url: 'https://site2.example.invalid/v.mp4' } }, clientRequest: { method: 'GET' } }),
    { url: 'https://site2.example.invalid/v.mp4', method: 'GET', credentialless: true }
  );
  assert.throws(() => plugin.buildContentRequest({ data: {}, clientRequest: { method: 'GET' } }), /artifact_not_found/);
});

test('original media and metering survive public response filtering', () => {
  const data = { output: { video_url: 'https://cdn.example/a.mp4', last_frame_url: 'https://cdn.example/f.png' },
    billing: [{ amount: 99 }], usage: { duration: 7, input_video_duration: 2, output_video_duration: 5, SR: 720, list_price: 1 } };
  const task = { task_id: 'test', data, status: 'SUCCESS' };
  const raw = structuredClone(data);
  for (const hook of ['taskCreated', 'taskStatus']) {
    const reply = plugin.native[hook]({}, task);
    assert.equal(reply.billing, undefined);
    assert.equal(reply.usage.list_price, undefined);
    assert.equal(reply.output.video_url, data.output.video_url);
    assert.equal(reply.output.last_frame_url, data.output.last_frame_url);
  }
  assert.deepEqual(plugin.extractUsageOnComplete({model:'happywan',state:{happywanSplit:true}}, {}, data), { seconds: 5, input_video_seconds: 2, resolution: '720P' });
  assert.deepEqual(data, raw);
});

const std='wan3.0-video', prime=std+'-prime';
const reference={type:'reference_video',url:'https://cdn.example/ref.mp4'};
function wan(publicModel=std, parameters={duration:5,resolution:'720P'}) {
  const name=publicModel.replace('.', '-');
  return {model:name, upstreamModel:publicModel, baseUrl:base, config:{wan3Models:{[name]:'private-example'}},
    requestBody:{model:name,metadata:{input:{prompt:'test',media:[reference]},parameters}},usagePurpose:'facts'};
}
function accepted(ctx) {
  return plugin.parseSubmitResponse(ctx,{body:{output:{task_id:'local-test'}}}).state;
}
test('factory key and public models keep non-video protocols and separate meters',()=>{
  assert.equal(plugin.meta.author.name, 'zshenghai');
  assert.equal(plugin.meta.key,'alibaba');
  assert.equal(plugin.meta.channelConfig.properties.happywanSplit.default,true);
  assert.deepEqual(plugin.meta.channelTypes,[17]);
  assert.ok(plugin.meta.protocols.some(p=>p.name==='openai_image'));
  assert.ok(plugin.meta.protocols.some(p=>p.name==='openai_responses'));
  for(const name of [std,prime,...MODELS]){
    assert.ok(plugin.meta.models.includes(name));
    assert.ok(plugin.meta.protocols.find(p=>p.name==='openai_video').models.includes(name));
    const profiles=plugin.meta.usageProfiles.filter(p=>p.models.includes(name));
    assert.equal(profiles.length,1);
    assert.deepEqual(Object.keys(profiles[0].schema).sort(),MODELS.includes(name)?
      ['input_video_seconds','resolution','seconds']:['resolution','seconds','served_model']);
  }
});
for(const model of [std,prime]) {
  test(model+' maps only the outbound body on native and OpenAI video',()=>{
    const ctx=wan(model);
    for(const decode of [
      ()=>plugin.native.createVideoTask({path:new URL(SUBMIT).pathname,body:{kind:'json',value:{model:ctx.model,...ctx.requestBody.metadata}}}),
      ()=>plugin.protocols.openai_video.decodeRequest({...ctx,body:{kind:'json',value:{model:ctx.model,seconds:5,resolution:'720P',prompt:'hi',media:[reference]}}}),
    ]){
      const intent=decode();
      assert.equal(intent.model,ctx.model);
      const opts={...ctx,requestBody:intent.requestBody};
      const submit=plugin.buildSubmitRequest(opts);
      assert.equal(submit.body.model,'private-example');
      assert.equal(submit.url,SUBMIT);
      assert.equal(submit.model,undefined);
      assert.equal(submit.body.parameters.duration,5);
      assert.deepEqual(plugin.extractUsage(opts),{seconds:30,resolution:'720P',served_model:model});
      assert.deepEqual(accepted(opts),{wan3:true});
    }
  });
  test(model+' fails safely on missing mapping or client override',()=>{
    const ctx=wan(model);
    for (const bad of [undefined,'','bad value','a\nb',false,{}]){
      const config={wan3Models:bad===undefined?{}:{[ctx.model]:bad}};
      assert.throws(()=>plugin.buildSubmitRequest({...ctx,config}),/outbound model/);
    }
    assert.throws(()=>plugin.buildSubmitRequest({...ctx,upstreamModel:model===prime?std:prime}),/disagree/);
    ctx.requestBody.metadata.model='rogue';
    assert.throws(()=>plugin.buildSubmitRequest(ctx),/model/);
    assert.throws(()=>plugin.buildSubmitRequest(wan(model,{duration:31})),/duration/);
    assert.throws(()=>plugin.buildSubmitRequest({...wan(model),upstreamModel:'unknown'}),/unsupported Wan/);
  });
}
function settle(model,usage) {
  const ctx=wan(model);
  return plugin.extractUsageOnComplete({model:ctx.model,upstreamModel:model,state:accepted(ctx)}, {status:'SUCCESS'}, {usage});
}
test('Wan total seconds and actual Prime model are independent of later channel configuration',()=>{
  const parts={input_video_duration:2.25,output_video_duration:5,SR:720};
  const expected={seconds:7.25,resolution:'720P',served_model:std};
  assert.deepEqual(settle(std,parts),expected);
  assert.deepEqual(settle(std,{duration:7.25, input_video_duration:2.25,SR:720}),expected);
  assert.deepEqual(settle(prime,{...parts,duration:7.25,served_model:std}),expected);
  assert.deepEqual(settle(prime,{...parts,duration:7.25,served_model:prime}),{...expected,served_model:prime});
  assert.deepEqual(settle(prime,{...parts,duration:7.25}),{});
  assert.deepEqual(settle(std,{...parts,duration:6}),{});
  for(const duration of [-1,0,31,'5',Infinity,NaN])assert.deepEqual(settle(std,{duration,SR:720}),{});
  assert.deepEqual(settle(std,{input_video_duration:16,duration:24,SR:480}),{});
  assert.deepEqual(settle(std,{duration:5,served_model:'other',SR:720}),{});
});
test('new split HappyWan and old combined HappyWan keep their own settlement after a switch',()=>{
  for(const model of MODELS) {
    const ctx=driver({prompt:'test',media:[reference]},{duration:5,resolution:'720P'},{model,upstreamModel:model});
    const old={...ctx,config:{}};
    const body={usage:{duration:7,output_video_duration:5,input_video_duration:2,SR:720}};
    assert.deepEqual(accepted(ctx),{happywanSplit:true});
    assert.deepEqual(plugin.extractUsageOnComplete({model,state:accepted(ctx),config:{}},{status:'SUCCESS'},body),
      {seconds:5,input_video_seconds:2,resolution:'720P'});
    assert.deepEqual(plugin.extractUsageOnComplete({model,state:accepted(old),config:ctx.config},{status:'SUCCESS'},body),
      {seconds:7,resolution:'720P'});
    assert.deepEqual(plugin.extractUsageOnComplete({model,state:accepted(ctx)},{status:'FAILURE'},body),{});
  }
});
test('omitted duration, nullish media and zero values do not force a five-second HappyWan job',()=>{
  const ctx=driver({prompt:'x'},{audio:false,seed:0,watermark:false});
  assert.deepEqual(plugin.buildSubmitRequest(ctx).body.parameters,{audio:false,seed:0,watermark:false});
  assert.deepEqual(plugin.extractUsage(ctx),{seconds:45,input_video_seconds:0,resolution:'1080P'});
  for(const duration of [true,[],{},-2,46])assert.throws(()=>plugin.extractUsage(driver({prompt:'x'},{duration})),/duration/);
});
