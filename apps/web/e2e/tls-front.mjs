// Minimal TLS front for E2E, standing in for Caddy: terminates HTTPS and
// forwards to the standalone web server, preserving Host and Origin.
// Usage: node tls-front.mjs <listenPort> <webPort> <cert> <key>
import { readFileSync } from 'node:fs';
import http from 'node:http';
import https from 'node:https';

const [listenPort, webPort, cert, key] = process.argv.slice(2);
https
  .createServer({ cert: readFileSync(cert), key: readFileSync(key) }, (req, res) => {
    const upstream = http.request(
      { hostname: '127.0.0.1', port: Number(webPort), path: req.url, method: req.method, headers: { ...req.headers, 'x-forwarded-proto': 'https' } },
      (up) => {
        res.writeHead(up.statusCode ?? 502, up.headers);
        up.pipe(res);
      },
    );
    upstream.on('error', () => res.writeHead(502).end());
    req.pipe(upstream);
  })
  .listen(Number(listenPort), '127.0.0.1');
