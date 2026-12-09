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

test('resolvePort reads PORT and falls back to default', () => {
  assert.strictEqual(resolvePort({ PORT: '3000' }), 3000);
  assert.strictEqual(resolvePort({}), DEFAULT_PORT);
  assert.strictEqual(resolvePort({ PORT: 'abc' }), DEFAULT_PORT);
  assert.strictEqual(resolvePort({ PORT: '70000' }), DEFAULT_PORT);
  for (const bad of ['0.5', '3000abc', '0', '-1', '', '1e3']) {
    assert.strictEqual(resolvePort({ PORT: bad }), DEFAULT_PORT, `PORT=${bad}`);
  }
});

test('resolvePort rejects non-integer and out-of-range values', () => {
  for (const bad of ['0.5', '3000.7', '0', '-1', '1e3', '80abc', '', ' ', '65536']) {
    assert.strictEqual(resolvePort({ PORT: bad }), DEFAULT_PORT, `PORT=${JSON.stringify(bad)}`);
  }
  assert.strictEqual(resolvePort({ PORT: '1' }), 1);
  assert.strictEqual(resolvePort({ PORT: '65535' }), 65535);
  assert.strictEqual(resolvePort({ PORT: ' 3000 ' }), 3000);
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
