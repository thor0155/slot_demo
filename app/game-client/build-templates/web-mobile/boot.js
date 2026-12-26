// Starts the game, in place of the inline script of Cocos's template: the
// Content Security Policy (docker/18-csp.envsh) allows no inline script.
// The canvas keeps the browser's context menu away (a long press on mobile).
document.getElementById('GameCanvas').addEventListener('contextmenu', function (e) {
  e.preventDefault();
});
// the entry's name, which the build gives (index.ejs)
System.import(document.currentScript.dataset.index).catch(function (err) {
  console.error(err);
});
