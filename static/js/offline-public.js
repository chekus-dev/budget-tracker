// Signed-out pages: makes them open without internet and says what still needs it.
(function () {
    if ('serviceWorker' in navigator) navigator.serviceWorker.register('/sw.js');

    var bar;
    function status() {
        if (!bar) {
            bar = document.createElement('div');
            bar.id = 'offline-bar';
            bar.setAttribute('role', 'status');
            bar.textContent = 'You are offline. Signing in and signing up need internet.';
            bar.style.cssText = 'position:fixed;left:12px;right:12px;bottom:16px;max-width:420px;margin:0 auto;padding:11px 14px;border-radius:14px;background:#022a5b;color:#fff;border-left:4px solid #f2bd30;font-size:12.5px;font-weight:600;z-index:150;box-shadow:0 10px 24px -10px rgba(2,28,63,.7)';
            document.body.appendChild(bar);
        }
        bar.hidden = navigator.onLine;
    }
    window.addEventListener('online', status);
    window.addEventListener('offline', status);
    // Stops a form being sent into nowhere, which would lose what was typed.
    document.addEventListener('submit', function (e) {
        if (navigator.onLine) return;
        e.preventDefault();
        e.stopImmediatePropagation();
        status();
    }, true);
    status();
})();
