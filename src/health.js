const http = require('node:http');

const HEALTH_PATH = '/healthz';
const DEFAULT_PORT = 8080;

function sendJson(res, status, body, extraHeaders = {}) {
  const payload = JSON.stringify(body);
  res.writeHead(status, {
    'Content-Type': 'application/json',
    'Content-Length': Buffer.byteLength(payload),
    ...extraHeaders,
  });
  res.end(payload);
}

function handleRequest(req, res) {
  let pathname;
  try {
    pathname = new URL(req.url, 'http://localhost').pathname;
  } catch {
    return sendJson(res, 400, { error: 'bad request' });
  }
  if (pathname !== HEALTH_PATH) {
    return sendJson(res, 404, { error: 'not found' });
  }
  if (req.method !== 'GET') {
    return sendJson(res, 405, { error: 'method not allowed' }, { Allow: 'GET' });
  }
  return sendJson(res, 200, { status: 'healthy' });
}

function createHealthServer() {
  return http.createServer(handleRequest);
}

function resolvePort(env = process.env) {
  const raw = typeof env.PORT === 'string' ? env.PORT.trim() : '';
  if (!/^\d+$/.test(raw)) return DEFAULT_PORT;
  const parsed = Number(raw);
  return parsed >= 1 && parsed <= 65535 ? parsed : DEFAULT_PORT;
}

module.exports = { HEALTH_PATH, DEFAULT_PORT, handleRequest, createHealthServer, resolvePort };
