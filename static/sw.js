// Budget Tracker service worker: lets the app open without internet.
const FILES = 'bt-files-v1';   // styles, scripts, icons
const PAGES = 'bt-pages-v1';   // your own pages: cleared on sign out
const SAVE = ['/', '/trends', '/goals', '/archive', '/recurring', '/settings', '/help', '/support', '/terms'];
const PUBLIC = ['/login', '/register', '/forgot-password', '/terms'];  // open to visitors
const SIGNED_OUT = ['/login', '/register', '/logout'];

self.addEventListener('install', e => {
    e.waitUntil(caches.open(FILES).then(c => c.add('/static/offline.html')).then(savePublic).then(() => self.skipWaiting()));
});
self.addEventListener('activate', e => { e.waitUntil(self.clients.claim()); });

const forget = () => caches.delete(PAGES);

async function keep(request, response) {
    const path = new URL(request.url || request, location.origin).pathname;
    if (response.ok && !response.redirected && SAVE.includes(path)) {
        await (await caches.open(PAGES)).put(request, response.clone());
    }
}

async function keepPublic(path, response) {
    if (response.ok && !response.redirected && PUBLIC.includes(path)) {
        await (await caches.open(FILES)).put(path, response.clone());
    }
}

// Saves the visitor pages and their styles. A failure here never blocks install.
async function savePublic() {
    const files = await caches.open(FILES);
    for (const path of PUBLIC) {
        try {
            const res = await fetch(path);
            if (!res.ok || res.redirected) continue;
            const html = await res.clone().text();
            await keepPublic(path, res);
            for (const m of html.matchAll(/(?:src|href)="(\/static\/[^"#]+)"/g)) {
                try { if (!(await files.match(m[1]))) await files.add(m[1]); } catch (err) {}
            }
        } catch (err) {}
    }
}

async function page(request) {
    const path = new URL(request.url).pathname;
    try {
        const response = await fetch(request);
        // A redirect to the sign-in page means this person is signed out.
        const to = response.headers.get('Location') || response.url || '';
        if (SIGNED_OUT.includes(path) || /\/login(\?|$)/.test(to)) await forget();
        else await keep(request, response);
        await keepPublic(path, response);
        return response;
    } catch (err) {
        const pages = await caches.open(PAGES);
        return (await pages.match(request)) ||
            (await pages.match(request, { ignoreSearch: true })) ||
            (PUBLIC.includes(path) && await caches.match(path)) ||
            (path === '/' && await caches.match('/login')) ||
            (await caches.match('/static/offline.html'));
    }
}

async function file(request) {
    const cache = await caches.open(FILES);
    const saved = await cache.match(request);
    const fresh = fetch(request).then(res => {
        if (res.ok || res.type === 'opaque') cache.put(request, res.clone());
        return res;
    });
    if (saved) { fresh.catch(() => {}); return saved; }
    return fresh.catch(async () => (await cache.match(request, { ignoreSearch: true })) || Response.error());
}

self.addEventListener('fetch', e => {
    const request = e.request, url = new URL(request.url);
    if (url.origin === location.origin && url.pathname === '/logout') {
        e.waitUntil(forget());
        return;
    }
    if (request.method !== 'GET') return;
    if (url.hostname === 'cdnjs.cloudflare.com') { e.respondWith(file(request)); return; }
    if (url.origin !== location.origin) return;
    if (url.pathname.startsWith('/static/')) { e.respondWith(file(request)); return; }
    if (request.mode === 'navigate') e.respondWith(page(request));
});

// Saves the main pages (and their styles) ahead of time.
self.addEventListener('message', e => {
    if (e.data !== 'save-pages') return;
    e.waitUntil((async () => {
        const files = await caches.open(FILES);
        for (const path of ['/', '/trends', '/goals', '/archive']) {
            try {
                const res = await fetch(path, { credentials: 'same-origin' });
                if (!res.ok || res.redirected) continue;
                const html = await res.clone().text();
                await keep(path, res);
                for (const m of html.matchAll(/(?:src|href)="(\/static\/[^"#]+|https:\/\/cdnjs\.cloudflare\.com\/[^"]+\.js)"/g)) {
                    if (await files.match(m[1])) continue;
                    try {
                        const f = await fetch(m[1], m[1][0] === '/' ? {} : { mode: 'no-cors' });
                        if (f.ok || f.type === 'opaque') await files.put(m[1], f);
                    } catch (err) {}
                }
            } catch (err) {}
        }
    })());
});
