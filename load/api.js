// Load test of the API (RNF-03: p95 below 300 ms with the instance awake).
// Runs only against STAGING (load-test.yml), never production.
//
//   k6 run -e API_URL=https://loja-da-quinta-api-staging.onrender.com \
//          -e GESTOR_EMAIL=... -e GESTOR_PASSWORD=... load/api.js
//
// Read-only: it never writes to the database, so it can run any time without
// changing staging. It talks to Render directly (not through the Vercel
// rewrite) to measure the API itself.
//
// 1. setup: wakes the API (cold start, ADR-0007), logs in once and logs out
//    straight away. Logout revokes the refresh token; the 15-minute access
//    token keeps working, so the run leaves no session behind.
// 2. warmup (30 s, 5 req/s): not counted in the thresholds.
// 3. load (3 min, 15 req/s): a mix of the reads of the busiest screens. The
//    API limits each IP to 20 req/s, so 15 stays below it and every request
//    is measured, not refused with 429.
import { check, fail, sleep } from 'k6'
import http from 'k6/http'

const API = (__ENV.API_URL || 'https://loja-da-quinta-api-staging.onrender.com') + '/api/v1'

if (API.includes('loja-da-quinta-api.onrender.com')) {
  throw new Error('The load test never runs against production.')
}

export const options = {
  scenarios: {
    warmup: { executor: 'constant-arrival-rate', rate: 5, timeUnit: '1s', duration: '30s', preAllocatedVUs: 5, maxVUs: 20 },
    load: {
      executor: 'constant-arrival-rate',
      rate: 15,
      timeUnit: '1s',
      duration: '3m',
      startTime: '30s',
      preAllocatedVUs: 10,
      maxVUs: 50,
    },
  },
  thresholds: {
    'http_req_duration{scenario:load}': ['p(95)<300'],
    'http_req_failed{scenario:load}': ['rate<0.01'],
    'checks{scenario:load}': ['rate>0.99'],
  },
  summaryTrendStats: ['avg', 'med', 'p(90)', 'p(95)', 'p(99)', 'max'],
}

// A day as AAAA-MM-DD. UTC is close enough to Lisbon for a load test: it only
// picks which day's data is read.
function day(daysAgo) {
  return new Date(Date.now() - daysAgo * 86_400_000).toISOString().slice(0, 10)
}

export function setup() {
  for (let i = 0; i < 12; i++) {
    const res = http.get(`${API}/healthz`, { timeout: '60s', tags: { name: 'setup' } })
    if (res.status === 200) break
    sleep(5)
  }
  const login = http.post(
    `${API}/auth/login`,
    JSON.stringify({ email: __ENV.GESTOR_EMAIL, password: __ENV.GESTOR_PASSWORD }),
    { headers: { 'Content-Type': 'application/json', 'X-CSRF': '1' }, tags: { name: 'setup' } },
  )
  if (login.status !== 200) fail(`login failed with status ${login.status}`)
  const token = login.json('accessToken')
  http.post(`${API}/auth/logout`, null, { headers: { 'X-CSRF': '1' }, tags: { name: 'setup' } })

  const products = http.get(`${API}/products`, { headers: { Authorization: `Bearer ${token}` }, tags: { name: 'setup' } })
  const list = products.status === 200 ? products.json() : []
  return { token, productId: Array.isArray(list) && list.length > 0 ? list[0].id : undefined }
}

// Weighted mix: the public catalog is what most visitors load; the backoffice
// screens are stock, products, the day's sales and the reports.
const requests = [
  { weight: 30, name: 'GET /public/catalog', auth: false, path: () => '/public/catalog' },
  { weight: 20, name: 'GET /stock', auth: true, path: () => '/stock' },
  { weight: 15, name: 'GET /products', auth: true, path: () => '/products' },
  { weight: 10, name: 'GET /sales', auth: true, path: () => `/sales?date=${day(0)}` },
  { weight: 10, name: 'GET /reports/sales', auth: true, path: () => `/reports/sales?from=${day(30)}&to=${day(0)}&groupBy=day` },
  { weight: 5, name: 'GET /products/{id}', auth: true, path: (d) => (d.productId ? `/products/${d.productId}` : '/products') },
  { weight: 5, name: 'GET /me', auth: true, path: () => '/me' },
  { weight: 5, name: 'GET /healthz', auth: false, path: () => '/healthz' },
]
const total = requests.reduce((n, r) => n + r.weight, 0)

export default function (data) {
  let pick = Math.random() * total
  const req = requests.find((r) => (pick -= r.weight) < 0) || requests[0]
  const headers = req.auth ? { Authorization: `Bearer ${data.token}` } : {}
  const res = http.get(`${API}${req.path(data)}`, { headers, tags: { name: req.name } })
  check(res, { 'status 200': (r) => r.status === 200 })
}
