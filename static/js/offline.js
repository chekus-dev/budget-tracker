// Saves new entries on the phone when there is no internet, then uploads them.
(function () {
    if (window.btOffline) return;
    window.btOffline = true;

    function get(k) { try { return localStorage.getItem(k); } catch (e) { return null; } }
    function set(k, v) { try { localStorage.setItem(k, v); return true; } catch (e) { return false; } }
    function queue() { try { return JSON.parse(get('bt-queue')) || []; } catch (e) { return []; } }
    function mine() { var me = get('bt-user'); return queue().filter(function (q) { return q.owner === me; }); }
    function drop(id) { set('bt-queue', JSON.stringify(queue().filter(function (q) { return q.client_id !== id; }))); }

    var bar;
    function status() {
        var n = mine().length, text = '';
        if (n) text = n + (n === 1 ? ' entry' : ' entries') + ' saved on this phone. Uploads when you are online.';
        else if (!navigator.onLine) text = 'You are offline. New entries are saved on this phone.';
        if (!bar) {
            bar = document.createElement('div');
            bar.id = 'offline-bar';
            bar.setAttribute('role', 'status');
            bar.style.cssText = 'position:fixed;left:12px;right:12px;bottom:calc(92px + env(safe-area-inset-bottom,0px));max-width:420px;margin:0 auto;padding:10px 14px;border-radius:14px;background:#022a5b;color:#fff;border-left:4px solid #f2bd30;font-size:12.5px;font-weight:600;z-index:150;box-shadow:0 10px 24px -10px rgba(2,28,63,.7)';
            document.body.appendChild(bar);
        }
        bar.textContent = text;
        bar.hidden = !text;
    }

    function send(entry) {
        var stop = new AbortController(), timer = setTimeout(function () { stop.abort(); }, 10000);
        return fetch('/api/offline-add', {
            method: 'POST', body: new URLSearchParams(entry), redirect: 'manual', signal: stop.signal
        }).then(function (res) {
            if (res.status === 200) { drop(entry.client_id); return res.json(); }
            if (res.status === 400) {
                drop(entry.client_id);
                alert('This entry could not be saved: ' + entry.description + ' ' + entry.amount);
            }
            return null;
        }).catch(function () { return null; }).finally(function () { clearTimeout(timer); });
    }

    var busy = false;
    function flush() {
        if (busy || !navigator.onLine) return;
        var list = mine(), sent = 0;
        if (!list.length) return;
        busy = true;
        list.reduce(function (chain, entry) {
            return chain.then(function () { return send(entry).then(function (ok) { if (ok) sent++; }); });
        }, Promise.resolve()).then(function () {
            busy = false;
            status();
            if (sent && !document.querySelector('.modal:not([hidden])')) location.reload();
        });
    }

    function today() {
        var d = new Date();
        return d.getFullYear() + '-' + String(d.getMonth() + 1).padStart(2, '0') + '-' + String(d.getDate()).padStart(2, '0');
    }

    // Runs before the app's own handlers. Only new entries, never edits.
    document.addEventListener('submit', function (e) {
        var form = e.target;
        if (form.id !== 'add-form' || !/\/add$/.test(form.getAttribute('action') || '')) return;
        var owner = get('bt-user');
        if (!owner) return;
        var data = new FormData(form);
        var entry = {
            client_id: (window.crypto && crypto.randomUUID) ? crypto.randomUUID() : Date.now() + '-' + Math.random().toString(16).slice(2),
            owner: owner,
            description: data.get('description') || '',
            amount: data.get('amount') || '',
            category: data.get('category') || '',
            kind: data.get('kind') || 'expense',
            date: data.get('date') || today()
        };
        // Written down first, so a dropped connection cannot lose it.
        if (!set('bt-queue', JSON.stringify(queue().concat([entry])))) return;
        e.preventDefault();
        e.stopImmediatePropagation();
        var button = form.querySelector('button[type="submit"]');
        if (button) button.disabled = true;
        busy = true;
        (navigator.onLine ? send(entry) : Promise.resolve(null)).then(function (saved) {
            busy = false;
            if (button) button.disabled = false;
            if (saved) { location.href = '/?month=' + saved.month; return; }
            form.reset();
            var modal = form.closest('.modal');
            var close = modal && modal.querySelector('[data-close-modal]');
            if (close) close.click();
            status();
        });
    }, true);

    window.addEventListener('online', function () { status(); flush(); });
    window.addEventListener('offline', status);

    fetch('/api/offline-user', { redirect: 'manual' }).then(function (res) {
        return res.ok ? res.json() : null;
    }).then(function (me) {
        if (me) set('bt-user', me.user);
        status();
        flush();
        if (me && 'serviceWorker' in navigator) {
            navigator.serviceWorker.ready.then(function (reg) { if (reg.active) reg.active.postMessage('save-pages'); });
        }
    }).catch(status);

    if ('serviceWorker' in navigator) navigator.serviceWorker.register('/sw.js');
})();
