const { test } = require('node:test');
const assert = require('node:assert');
const http = require('node:http');
const net = require('node:net');
const { handleRequest, createHealthServer, resolvePort, DEFAULT_PORT } = require('./health');

function fakeRes() {
  return {
    status: null,
    headers: null,
    body: null,
    writeHead(status, headers) {
      this.status = status;
      this.headers = headers;
    },
    end(body) {
      this.body = body;
    },
  };
}

test('GET /healthz returns 200 with healthy JSON', () => {
  const res = fakeRes();
  handleRequest({ method: 'GET', url: '/healthz' }, res);
  assert.strictEqual(res.status, 200);
  assert.strictEqual(res.headers['Content-Type'], 'application/json');
  assert.deepStrictEqual(JSON.parse(res.body), { status: 'healthy' });
});

test('GET /healthz ignores query strings', () => {
  const res = fakeRes();
  handleRequest({ method: 'GET', url: '/healthz?probe=1' }, res);
  assert.strictEqual(res.status, 200);
});

test('unknown paths return 404', () => {
  const res = fakeRes();
  handleRequest({ method: 'GET', url: '/other' }, res);
  assert.strictEqual(res.status, 404);
});

test('malformed request target returns 400 instead of throwing', () => {
  const res = fakeRes();
  handleRequest({ method: 'GET', url: '//[/' }, res);
  assert.strictEqual(res.status, 400);
});

test('non-GET methods on /healthz return 405 with Allow header', () => {
  const res = fakeRes();
  handleRequest({ method: 'POST', url: '/healthz' }, res);
  assert.strictEqual(res.status, 405);
  assert.strictEqual(res.headers.Allow, 'GET');
});

test('malformed request target returns 400 without throwing', () => {
  const res = fakeRes();
  assert.doesNotThrow(() => handleRequest({ method: 'GET', url: '//[/' }, res));
  assert.strictEqual(res.status, 400);
});

test('server survives a malformed request target and still serves /healthz', async () => {
  const server = createHealthServer();
  await new Promise((resolve) => server.listen(0, resolve));
  const { port } = server.address();
  const get = (path) =>
    new Promise((resolve, reject) => {
      const req = http.request({ port, method: 'GET', path, setHost: true }, (res) => {
        res.resume();
        res.on('end', () => resolve(res.statusCode));
      });
      req.on('error', reject);
      req.end();
    });
  try {
    assert.strictEqual(await get('//[/'), 400);
    assert.strictEqual(await get('/healthz'), 200);
  } finally {
    await new Promise((resolve) => server.close(resolve));
  }
});

test('resolvePort reads PORT and falls back to default', () => {
  assert.strictEqual(resolvePort({ PORT: '3000' }), 3000);
  assert.strictEqual(resolvePort({}), DEFAULT_PORT);
  assert.strictEqual(resolvePort({ PORT: 'abc' }), DEFAULT_PORT);
  assert.strictEqual(resolvePort({ PORT: '70000' }), DEFAULT_PORT);
});

test('real server answers /healthz end to end', async () => {
  const server = createHealthServer();
  await new Promise((resolve) => server.listen(0, resolve));
  const { port } = server.address();
  try {
    const { status, type, body } = await new Promise((resolve, reject) => {
      http.get({ port, path: '/healthz' }, (res) => {
        let data = '';
        res.on('data', (c) => (data += c));
        res.on('end', () => resolve({ status: res.statusCode, type: res.headers['content-type'], body: data }));
      }).on('error', reject);
    });
    assert.strictEqual(status, 200);
    assert.strictEqual(type, 'application/json');
    assert.deepStrictEqual(JSON.parse(body), { status: 'healthy' });
  } finally {
    await new Promise((resolve) => server.close(resolve));
  }
});

test('server survives a malformed request target', async () => {
  const server = createHealthServer();
  await new Promise((resolve) => server.listen(0, resolve));
  const { port } = server.address();
  const rawRequest = (target) =>
    new Promise((resolve, reject) => {
      const socket = net.connect(port, '127.0.0.1', () => {
        socket.write(`GET ${target} HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n\r\n`);
      });
      let data = '';
      socket.on('data', (c) => (data += c));
      socket.on('end', () => resolve(data));
      socket.on('error', reject);
    });
  try {
    assert.match(await rawRequest('//[/'), /^HTTP\/1\.1 400 /);
    assert.match(await rawRequest('/healthz'), /^HTTP\/1\.1 200 /);
  } finally {
    await new Promise((resolve) => server.close(resolve));
  }
});
