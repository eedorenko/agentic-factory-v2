const { createHealthServer, resolvePort, HEALTH_PATH } = require('./health');

const port = resolvePort();
const server = createHealthServer();

server.listen(port, () => {
  console.log(`Health server listening on port ${server.address().port} (GET ${HEALTH_PATH})`);
});

for (const signal of ['SIGINT', 'SIGTERM']) {
  process.on(signal, () => server.close(() => process.exit(0)));
}
