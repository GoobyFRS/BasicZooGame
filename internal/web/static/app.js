// Zoo Boss client. Plain ES2017 on purpose: it must run in old browsers.
// The server owns the game; this file draws its state and reports what she does.
(function () {
  'use strict';

  var $ = function (id) { return document.getElementById(id); };
  var WEATHER = { sunny: '☀️', cloudy: '☁️', rainy: '🌧️', snowy: '❄️' };
  var COLORS = ['#cc0000', '#0044cc', '#008800', '#aa00aa', '#cc5500'];
  var LOREM = ('lorem ipsum dolor sit amet consectetur adipiscing elit sed do eiusmod tempor ' +
    'incididunt ut labore et dolore magna aliqua enim ad minim veniam quis nostrud exercitation ' +
    'ullamco laboris nisi aliquip ex ea commodo consequat duis aute irure in reprehenderit ' +
    'voluptate velit esse cillum eu fugiat nulla pariatur excepteur sint occaecat cupidatat non ' +
    'proident sunt culpa qui officia deserunt mollit anim id est laborum').split(' ');
  var MAX_WORDS_ON_PAGE = 2000;

  var state = null;

  function el(tag, className, text) {
    var e = document.createElement(tag);
    if (className) e.className = className;
    if (text !== undefined) e.textContent = text;
    return e;
  }
  function pick(list) { return list[Math.floor(Math.random() * list.length)]; }
  function between(a, b) { return a + Math.floor(Math.random() * (b - a + 1)); }
  function setText(e, text) { if (e.textContent !== String(text)) e.textContent = text; }

  function fillBar(bar, part, segments) {
    while (bar.children.length < segments) bar.appendChild(el('i'));
    var on = Math.floor(part * segments + 1e-6);
    for (var i = 0; i < segments; i++) bar.children[i].className = i < on ? 'on' : '';
  }

  // Restart a CSS animation on an element.
  function hop(e) {
    e.classList.remove('hop');
    void e.offsetWidth;
    e.classList.add('hop');
  }

  function party(e, ms) {
    clearTimeout(e.partyTimer);
    e.hidden = true;
    void e.offsetWidth;
    e.hidden = false;
    e.partyTimer = setTimeout(function () { e.hidden = true; }, ms);
  }

  // ---- Server ----

  var sent = 0, applied = 0, failures = 0, busy = false;
  var pendingWords = 0; // typed, not sent yet
  var sendingWords = 0; // sent, not answered yet

  function call(path, body) {
    var id = ++sent;
    var options = { method: 'GET' };
    if (body) {
      options = { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) };
    }
    var timeout = new Promise(function (_, reject) {
      setTimeout(function () { reject(new Error('timeout')); }, 5000);
    });
    var request = fetch('/api/' + path, options).then(function (r) {
      if (!r.ok && r.status !== 409) throw new Error('status ' + r.status);
      return r.json().then(function (s) {
        failures = 0;
        $('asleep').hidden = true;
        if (id > applied) { // ignore answers that arrive out of order
          applied = id;
          if (path === 'type') sendingWords = 0; // now part of the answer
          draw(s);
        }
        return r.ok;
      });
    });
    return Promise.race([request, timeout]).catch(function (err) {
      failures++;
      if (failures >= 2) $('asleep').hidden = false;
      throw err;
    });
  }

  // Once a second: send new words if there are any, otherwise just ask.
  function poll() {
    if (busy || document.hidden) return;
    busy = true;
    var words = pendingWords;
    sendingWords = words;
    pendingWords = 0;
    var done = function () { sendingWords = 0; busy = false; };
    (words ? call('type', { words: words }) : call('state')).then(done, function () {
      pendingWords += words;
      done();
    });
  }
  setInterval(poll, 1000);
  document.addEventListener('visibilitychange', poll);

  function act(path, body) {
    return call(path, body).catch(function () { return false; }); // she can just click again
  }

  // ---- Drawing ----

  function draw(s) {
    var old = state;
    state = s;

    setText($('money'), s.money);
    setText($('level'), s.level);
    fillBar($('xp-bar'), s.level_part, 20);
    drawPayoutBar();
    drawSky(s);
    drawZoo(s);
    drawShop(s);
    drawAlert(s);
    drawReport(s);

    if (old) {
      if (Math.floor(s.words / s.words_per_payout) > Math.floor(old.words / s.words_per_payout)) {
        party($('payout'), 2500);
      }
      if (s.level > old.level) {
        setText($('sticker-level'), s.level);
        party($('sticker'), 4000);
      }
    }
  }

  function drawPayoutBar() {
    if (!state) return;
    var per = state.words_per_payout;
    fillBar($('payout-bar'), Math.min(1, (state.words % per + sendingWords + pendingWords) / per), 20);
  }

  function drawSky(s) {
    var w = $('weather');
    setText(w, WEATHER[s.weather] || '🌈');
    w.setAttribute('aria-label', s.weather_name);
    var x = s.day_part * 82;
    var y = 20 - Math.sin(s.day_part * Math.PI) * 20;
    $('sun').style.transform = 'translate(' + x.toFixed(1) + 'px,' + y.toFixed(1) + 'px)';
    var minutes = 9 * 60 + Math.floor(s.day_part * 32) * 15;
    var hour = Math.floor(minutes / 60);
    var min = minutes % 60;
    setText($('clock'), ((hour + 11) % 12 + 1) + ':' + (min < 10 ? '0' : '') + min + (hour < 12 ? ' AM' : ' PM'));
  }

  // Tiles and cards are only rebuilt when something about them changes, so a
  // redraw never swallows a click that is halfway through.
  var zooKey = '', shopKey = '';

  function drawZoo(s) {
    var owned = s.items.filter(function (it) { return it.owned; });
    var key = owned.map(function (it) { return it.id + it.broken; }).join();
    if (key === zooKey) return;
    zooKey = key;
    var zoo = $('zoo');
    zoo.textContent = '';
    zoo.className = owned.length > 8 ? 'many' : '';
    owned.forEach(function (it) {
      var tile = el('button', 'tile' + (it.broken ? ' broken' : ''));
      tile.tabIndex = -1;
      tile.setAttribute('aria-label', it.name);
      var face = el('span', 'face' + (it.broken ? ' shake' : ''), it.icon);
      tile.appendChild(face);
      tile.appendChild(el('small', '', it.name));
      if (it.broken) tile.appendChild(el('span', 'warn', '⚠️'));
      else tile.addEventListener('click', function () { hop(face); });
      zoo.appendChild(tile);
    });
  }

  function drawShop(s) {
    var next = s.items.filter(function (it) { return !it.owned; })
      .sort(function (a, b) { return a.level - b.level || a.price - b.price; }).slice(0, 3);
    var kind = function (it) { return it.locked ? 'locked' : it.pay_part >= 1 ? 'ready' : 'saving'; };
    var key = next.map(function (it) { return it.id + kind(it); }).join();
    var shop = $('shop');
    if (key !== shopKey) {
      shopKey = key;
      shop.textContent = '';
      next.forEach(function (it) {
        var k = kind(it);
        var card = el('button', 'card ' + k);
        card.tabIndex = -1;
        card.disabled = k !== 'ready';
        card.setAttribute('aria-label', (k === 'ready' ? 'Buy ' : 'Not yet: ') + it.name);
        card.appendChild(el('span', 'face', it.icon));
        if (k === 'locked') card.appendChild(el('span', 'lock', '🔒'));
        var meter = el('span', 'meter');
        meter.appendChild(el('span', 'icon', k === 'locked' ? '⭐' : '💰'));
        meter.appendChild(el('span', 'bar ' + (k === 'locked' ? 'xp' : 'coins')));
        card.appendChild(meter);
        card.appendChild(el('small', '', it.name + (k === 'locked' ? ' · level ' + it.level : ' · $' + it.price)));
        card.addEventListener('click', function () {
          card.disabled = true;
          act('buy', { id: it.id }).then(function () { card.disabled = false; });
        });
        shop.appendChild(card);
      });
    }
    next.forEach(function (it, i) {
      fillBar(shop.children[i].querySelector('.bar'), it.locked ? it.xp_part : it.pay_part, 10);
    });
  }

  function itemIcon(id) {
    var found = state.items.filter(function (it) { return it.id === id; })[0];
    return found ? found.icon : '🐾';
  }

  function drawAlert(s) {
    // The report goes first; anything still broken is waiting the next morning.
    var show = Boolean(s.alert) && s.phase === 'day';
    $('alert').hidden = !show;
    if (!show) return;
    setText($('alert-icon'), itemIcon(s.alert.item));
    setText($('alert-text'), s.alert.text);
  }

  $('fix-button').addEventListener('click', function () {
    if (!state || !state.alert) return;
    var icon = itemIcon(state.alert.item);
    act('fix', { alert_id: state.alert.id }).then(function (ok) {
      if (!ok) return;
      setText($('happy-icon'), icon);
      party($('happy'), 1600);
    });
  });

  // ---- End-of-day report ----

  var reportDay = 0, reportTimer = 0;

  function drawReport(s) {
    if (s.phase !== 'report') {
      $('report').hidden = true;
      reportDay = 0;
      clearTimeout(reportTimer);
      return;
    }
    if (reportDay === s.day) return; // already on screen
    reportDay = s.day;
    pendingWords = 0;

    var t = s.today;
    var rows = [
      [WEATHER[s.weather] || '🌈', null, s.weather_name],
      ['🎟️', t.guests, 'Guests'],
      ['💰', t.money, 'Money'],
      ['⭐', t.xp, 'Stars'],
      ['📝', t.words, 'Words'],
      ['🔧', t.fixed, 'Fixed'],
      ['🏆', s.levels_gained, 'Levels']
    ];
    setText($('stars'), new Array(t.stars + 1).join('🌟'));
    var box = $('rows');
    box.textContent = '';
    var cells = rows.map(function (r) {
      var row = el('div', 'row');
      row.appendChild(el('div', 'face', r[0]));
      var number = el('b', '', r[1] === null ? '' : 0);
      row.appendChild(number);
      row.appendChild(el('small', '', r[2]));
      box.appendChild(row);
      return { row: row, number: number, value: r[1] };
    });
    $('sun-button').classList.add('wait');
    $('report').hidden = false;

    var i = 0;
    clearTimeout(reportTimer);
    (function next() {
      if (i === cells.length) {
        $('sun-button').classList.remove('wait');
        return;
      }
      var c = cells[i++];
      c.row.classList.add('show');
      var step = 0;
      (function count() {
        step++;
        if (c.value !== null) c.number.textContent = Math.round(c.value * step / 8);
        reportTimer = setTimeout(step < 8 && c.value ? count : next, step < 8 && c.value ? 60 : 250);
      })();
    })();
  }

  $('sun-button').addEventListener('click', function () { act('next-day', {}); });

  // ---- Word doc ----

  var page = $('page'), caret = $('caret');
  var shown = [], paragraph = null, sentenceLeft = 0, sentencesLeft = 0, capital = true, scrolling = false;

  function addWord() {
    if (!paragraph) {
      paragraph = el('p');
      page.appendChild(paragraph);
      sentencesLeft = between(3, 5);
    }
    if (sentenceLeft === 0) {
      sentenceLeft = between(5, 12);
      capital = true;
    }

    var span;
    var known = state.known_words || [];
    if (known.length && Math.random() < state.known_word_chance) {
      span = el('span', 'known', pick(known));
      span.style.color = pick(COLORS);
    } else {
      var word = pick(LOREM);
      span = el('span', '', capital ? word.charAt(0).toUpperCase() + word.slice(1) : word);
    }
    capital = false;
    sentenceLeft--;
    var end = sentenceLeft === 0 ? pick(['.', '.', '.', '!', '?']) : Math.random() < 0.08 ? ',' : '';
    span.textContent += end + ' ';
    paragraph.appendChild(span);
    paragraph.appendChild(caret);
    shown.push(span);
    if (sentenceLeft === 0 && --sentencesLeft === 0) paragraph = null;

    if (shown.length > MAX_WORDS_ON_PAGE) {
      var oldest = shown.shift();
      var parent = oldest.parentNode;
      parent.removeChild(oldest);
      if (!parent.firstChild) parent.parentNode.removeChild(parent);
    }
    if (!scrolling) {
      scrolling = true;
      requestAnimationFrame(function () {
        scrolling = false;
        page.scrollTop = page.scrollHeight;
      });
    }
    pendingWords++;
    drawPayoutBar();
  }

  var NOT_TYPING = /^(Shift|Control|Alt|AltGraph|Meta|OS|CapsLock|NumLock|ScrollLock|Fn|FnLock|F5|F11|F12|Power|Sleep|WakeUp|(Audio|Media|Brightness|Launch|Browser|Keyboard).*)$/;
  // Shortcuts that would pop up a dialog or panel. Reload and the rest stay usable.
  var BLOCKED_SHORTCUTS = 'abdefghjopsu';

  function onKey(e) {
    if (e.ctrlKey || e.metaKey || e.altKey) {
      if (!e.shiftKey && !e.altKey && BLOCKED_SHORTCUTS.indexOf(String(e.key).toLowerCase()) >= 0) e.preventDefault();
      return false;
    }
    if (NOT_TYPING.test(e.key)) return false;
    // Also stops Enter and Space from pressing a button.
    e.preventDefault();
    return true;
  }
  window.addEventListener('keydown', function (e) {
    if (onKey(e) && !e.repeat && state && state.phase === 'day') addWord();
  }, true);
  window.addEventListener('keyup', onKey, true);
  document.addEventListener('contextmenu', function (e) { e.preventDefault(); });

  // ---- Taskbar ----

  $('zoo-button').addEventListener('click', function () {
    Array.prototype.forEach.call(document.querySelectorAll('#zoo .face:not(.shake)'), hop);
  });

  $('full-button').addEventListener('click', function () {
    var d = document, root = d.documentElement;
    if (d.fullscreenElement || d.webkitFullscreenElement) (d.exitFullscreen || d.webkitExitFullscreen).call(d);
    else if (root.requestFullscreen || root.webkitRequestFullscreen) (root.requestFullscreen || root.webkitRequestFullscreen).call(root);
  });

  poll();
})();
