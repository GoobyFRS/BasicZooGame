// Zoo Boss client. Plain ES2017 on purpose: it must run in old browsers.
// The server owns the game; this file draws its state and reports what she does.
//
// Everything sits inside one function that runs immediately. That keeps our names
// private, so they cannot clash with names the browser already uses.
(function () {
  // Strict mode turns silent mistakes, like a misspelled variable, into errors.
  'use strict';

  // This is needed so often that a short name keeps the rest readable.
  var byId = function (id) { return document.getElementById(id); };

  var WEATHER = { sunny: '☀️', cloudy: '☁️', rainy: '🌧️', snowy: '❄️' };
  // Dark enough to read on the white page.
  var COLORS = ['#cc0000', '#0044cc', '#008800', '#aa00aa', '#cc5500'];
  // One long string split on spaces is easier to edit than a list of quoted words.
  var LOREM = ('lorem ipsum dolor sit amet consectetur adipiscing elit sed do eiusmod tempor ' +
    'incididunt ut labore et dolore magna aliqua enim ad minim veniam quis nostrud exercitation ' +
    'ullamco laboris nisi aliquip ex ea commodo consequat duis aute irure in reprehenderit ' +
    'voluptate velit esse cillum eu fugiat nulla pariatur excepteur sint occaecat cupidatat non ' +
    'proident sunt culpa qui officia deserunt mollit anim id est laborum').split(' ');
  // An endless document would slowly make an old computer crawl.
  var MAX_WORDS_ON_PAGE = 2000;

  // The latest answer from the server. It is null until the first one arrives.
  var state = null;

  // ---- Small helpers ----

  function makeElement(tag, className, text) {
    var element = document.createElement(tag);
    if (className) element.className = className;
    // Compare with undefined, because 0 and '' are real text we may want to show.
    // textContent never runs HTML, so names from the config are always safe.
    if (text !== undefined) element.textContent = text;
    return element;
  }

  function pickRandom(list) { return list[Math.floor(Math.random() * list.length)]; }

  // The + 1 is there because Math.random never reaches 1, so without it the
  // highest number would never come up.
  function randomBetween(lowest, highest) {
    return lowest + Math.floor(Math.random() * (highest - lowest + 1));
  }

  // Skips the change when nothing is different, to save old browsers some work.
  function setText(element, text) {
    if (element.textContent !== String(text)) element.textContent = text;
  }

  // Bars are made of separate blocks to match the 90s look. They also let a child
  // see progress without reading a number.
  function fillBar(bar, part, segmentCount) {
    for (var missing = segmentCount - bar.children.length; missing > 0; missing--) {
      bar.appendChild(makeElement('i'));
    }
    // The tiny extra makes up for decimals that computers cannot store exactly.
    // Without it, a bar could stay one block short.
    var filledCount = Math.floor(part * segmentCount + 1e-6);
    for (var index = 0; index < segmentCount; index++) {
      bar.children[index].className = index < filledCount ? 'on' : '';
    }
  }

  // Restart a CSS animation on an element. Browsers skip a class that is removed
  // and added back at once. Reading offsetWidth makes them notice the removal.
  function hop(element) {
    element.classList.remove('hop');
    void element.offsetWidth;
    element.classList.add('hop');
  }

  // Show a celebration for a while. Hiding it first restarts its animation when
  // two happen close together, for the same reason as in hop.
  function party(element, milliseconds) {
    // Otherwise the timer from the last party would cut this one short.
    clearTimeout(element.partyTimer);
    element.hidden = true;
    void element.offsetWidth;
    element.hidden = false;
    element.partyTimer = setTimeout(function () { element.hidden = true; }, milliseconds);
  }

  // ---- Server ----

  // Requests are numbered so we can tell which answer is the newest.
  var lastSentId = 0;
  var lastAppliedId = 0;
  var failures = 0;
  var busy = false;
  // Words are counted in two places so the payout bar never jumps backward while
  // we wait for the server.
  var pendingWords = 0; // typed, not sent yet
  var sendingWords = 0; // sent, not answered yet

  function isCount(value) { return typeof value === 'number' && isFinite(value) && value >= 0; }

  // Checks an answer before we trust it. Drawing half of a broken answer could
  // leave the screen in a confusing mix of old and new.
  function isValidState(newState) {
    return Boolean(newState) && Array.isArray(newState.items) && Boolean(newState.today) &&
      (newState.phase === 'day' || newState.phase === 'report') &&
      [newState.money, newState.level, newState.words, newState.day, newState.day_part, newState.level_part].every(isCount) &&
      // The payout bar divides by this one, so zero is not allowed either.
      isCount(newState.words_per_payout) && newState.words_per_payout > 0;
  }

  function applyAnswer(requestId, path, newState) {
    if (!isValidState(newState)) throw new Error('the answer makes no sense');
    failures = 0;
    byId('asleep').hidden = true;
    // An older answer that arrives late would briefly undo what she just did.
    if (requestId <= lastAppliedId) return;
    lastAppliedId = requestId;
    if (path === 'type') sendingWords = 0; // now part of the answer
    draw(newState);
  }

  // Send one request and draw the answer. Gives back true if the server allowed
  // the action and false if it refused.
  function callServer(path, body) {
    var requestId = ++lastSentId;
    var options = { method: 'GET' };
    if (body) {
      options = { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) };
    }
    // fetch can wait for a very long time by itself, so race it against a timer.
    var timeout = new Promise(function (resolve, reject) {
      setTimeout(function () { reject(new Error('timeout')); }, 5000);
    });
    var request = fetch('/api/' + path, options).then(function (response) {
      // 409 means "not allowed right now". It still carries the current state, so
      // it is a normal answer and not a failure.
      if (!response.ok && response.status !== 409) throw new Error('status ' + response.status);
      return response.json().then(function (newState) {
        applyAnswer(requestId, path, newState);
        return response.ok;
      });
    });
    return Promise.race([request, timeout]).catch(function (error) {
      failures++;
      // One failure is often just a hiccup, so only show the sleeping animal
      // after a second one in a row.
      if (failures >= 2) byId('asleep').hidden = false;
      throw error;
    });
  }

  // Once a second: send new words if there are any, otherwise just ask.
  // Staying quiet while the tab is hidden is what lets the server pause the game.
  function poll() {
    // On a slow network, requests would pile up if we did not wait our turn.
    if (busy || document.hidden) return;
    busy = true;
    // Move the words out first, because she keeps typing while we wait.
    var words = pendingWords;
    sendingWords = words;
    pendingWords = 0;
    var finish = function () { sendingWords = 0; busy = false; };
    (words ? callServer('type', { words: words }) : callServer('state')).then(finish, function () {
      // Put the words back so they are sent again. Her work must not get lost.
      pendingWords += words;
      finish();
    });
  }
  setInterval(poll, 1000);
  // Also ask right away when she comes back to the tab, so the screen is not old.
  document.addEventListener('visibilitychange', poll);

  // For buttons. Errors are dropped on purpose: she cannot read a message, and
  // she can just click again.
  function doAction(path, body) {
    return callServer(path, body).catch(function () { return false; });
  }

  // ---- Drawing ----

  function draw(newState) {
    // Keep the old state, because comparing the two is how we spot a payout or a
    // new level that deserves a celebration.
    var oldState = state;
    state = newState;

    setText(byId('money'), newState.money);
    setText(byId('level'), newState.level);
    fillBar(byId('xp-bar'), newState.level_part, 20);
    drawPayoutBar();
    drawSky(newState);
    drawZoo(newState);
    drawShop(newState);
    drawAlert(newState);
    drawReport(newState);

    // There is no old state on the first draw. Without this check, every page
    // load would celebrate things that happened long ago.
    if (oldState) {
      var payoutsNow = Math.floor(newState.words / newState.words_per_payout);
      var payoutsBefore = Math.floor(oldState.words / newState.words_per_payout);
      if (payoutsNow > payoutsBefore) {
        party(byId('payout'), 2500);
      }
      if (newState.level > oldState.level) {
        setText(byId('sticker-level'), newState.level);
        party(byId('sticker'), 4000);
      }
    }
  }

  // Includes words the server has not counted yet, so the bar moves the moment
  // she presses a key instead of up to a second later.
  function drawPayoutBar() {
    if (!state) return;
    var wordsPerPayout = state.words_per_payout;
    var wordsSoFar = state.words % wordsPerPayout + sendingWords + pendingWords;
    fillBar(byId('payout-bar'), Math.min(1, wordsSoFar / wordsPerPayout), 20);
  }

  function drawSky(newState) {
    var weather = byId('weather');
    // The rainbow covers new weather added to the config without a picture here.
    setText(weather, WEATHER[newState.weather] || '🌈');
    weather.setAttribute('aria-label', newState.weather_name);

    // A sine curve rises and falls once, just like the sun does in a day. It is
    // subtracted because on a screen, smaller numbers are higher up.
    var sunLeft = newState.day_part * 82;
    var sunTop = 20 - Math.sin(newState.day_part * Math.PI) * 20;
    byId('sun').style.transform = 'translate(' + sunLeft.toFixed(1) + 'px,' + sunTop.toFixed(1) + 'px)';

    // The zoo is open from 9 to 5. That is 32 quarter hours, and moving in
    // quarters keeps the clock from racing.
    var minutesSinceMidnight = 9 * 60 + Math.floor(newState.day_part * 32) * 15;
    var hour = Math.floor(minutesSinceMidnight / 60);
    var minute = minutesSinceMidnight % 60;
    // Turns 13 into 1 but keeps 12 as 12, which a plain "hour % 12" would make 0.
    var hourOnClock = (hour + 11) % 12 + 1;
    setText(byId('clock'), hourOnClock + ':' + (minute < 10 ? '0' : '') + minute + (hour < 12 ? ' AM' : ' PM'));
  }

  // Tiles and cards are only rebuilt when something about them changes, so a
  // redraw never swallows a click that is halfway through. Each key is a short
  // text describing what is on screen now; a different key means "rebuild".
  var zooKey = '';
  var shopKey = '';

  function drawZoo(newState) {
    var ownedItems = newState.items.filter(function (item) { return item.owned; });
    var newKey = ownedItems.map(function (item) { return item.id + item.broken; }).join();
    if (newKey === zooKey) return;
    zooKey = newKey;

    var zoo = byId('zoo');
    zoo.textContent = '';
    // A big zoo needs a third column, because the page must never scroll.
    zoo.className = ownedItems.length > 8 ? 'many' : '';
    ownedItems.forEach(function (item) {
      var tile = makeElement('button', 'tile' + (item.broken ? ' broken' : ''));
      // Keeps the keyboard for typing: Tab can never land on a button.
      tile.tabIndex = -1;
      tile.setAttribute('aria-label', item.name);
      var face = makeElement('span', 'face' + (item.broken ? ' shake' : ''), item.icon);
      tile.appendChild(face);
      tile.appendChild(makeElement('small', '', item.name));
      // A broken animal is already shaking, so it does not hop as well.
      if (item.broken) tile.appendChild(makeElement('span', 'warn', '⚠️'));
      else tile.addEventListener('click', function () { hop(face); });
      zoo.appendChild(tile);
    });
  }

  function kindOfCard(item) {
    if (item.locked) return 'locked';
    return item.pay_part >= 1 ? 'ready' : 'saving';
  }

  function makeCard(item) {
    var kind = kindOfCard(item);
    var isLocked = kind === 'locked';
    var card = makeElement('button', 'card ' + kind);
    card.tabIndex = -1;
    card.disabled = kind !== 'ready';
    card.setAttribute('aria-label', (kind === 'ready' ? 'Buy ' : 'Not yet: ') + item.name);
    card.appendChild(makeElement('span', 'face', item.icon));
    if (isLocked) card.appendChild(makeElement('span', 'lock', '🔒'));
    // The picture beside the bar shows what she still needs: stars or coins.
    var meter = makeElement('span', 'meter');
    meter.appendChild(makeElement('span', 'icon', isLocked ? '⭐' : '💰'));
    meter.appendChild(makeElement('span', 'bar ' + (isLocked ? 'xp' : 'coins')));
    card.appendChild(meter);
    card.appendChild(makeElement('small', '', item.name + (isLocked ? ' · level ' + item.level : ' · $' + item.price)));
    card.addEventListener('click', function () {
      // Off until the answer is in, so excited clicking sends one request.
      card.disabled = true;
      doAction('buy', { id: item.id }).then(function () { card.disabled = false; });
    });
    return card;
  }

  function drawShop(newState) {
    // Show only the next three, soonest first, so the choice stays small.
    var nextItems = newState.items.filter(function (item) { return !item.owned; })
      .sort(function (first, second) { return first.level - second.level || first.price - second.price; })
      .slice(0, 3);
    var newKey = nextItems.map(function (item) { return item.id + kindOfCard(item); }).join();
    var shop = byId('shop');
    if (newKey !== shopKey) {
      shopKey = newKey;
      shop.textContent = '';
      nextItems.forEach(function (item) { shop.appendChild(makeCard(item)); });
    }
    // The bars change all the time, so they are updated without a rebuild.
    nextItems.forEach(function (item, index) {
      fillBar(shop.children[index].querySelector('.bar'), item.locked ? item.xp_part : item.pay_part, 10);
    });
  }

  function itemIcon(id) {
    var found = state.items.filter(function (item) { return item.id === id; })[0];
    return found ? found.icon : '🐾';
  }

  function drawAlert(newState) {
    // The report goes first; anything still broken is waiting the next morning.
    var show = Boolean(newState.alert) && newState.phase === 'day';
    byId('alert').hidden = !show;
    if (!show) return;
    setText(byId('alert-icon'), itemIcon(newState.alert.item));
    setText(byId('alert-text'), newState.alert.text);
  }

  byId('fix-button').addEventListener('click', function () {
    if (!state || !state.alert) return;
    // Look up the picture now, because the alert is gone once it has been fixed.
    var icon = itemIcon(state.alert.item);
    doAction('fix', { alert_id: state.alert.id }).then(function (allowed) {
      if (!allowed) return;
      setText(byId('happy-icon'), icon);
      party(byId('happy'), 1600);
    });
  });

  // ---- End-of-day report ----

  // Which day's report is on screen, or 0 for none. The server keeps sending the
  // same report every second, and each one would restart the animation.
  var reportDay = 0;
  var reportTimers = [];
  var COUNT_STEPS = 8;

  function stopReportTimers() {
    reportTimers.forEach(function (timer) { clearTimeout(timer); });
    reportTimers = [];
  }

  // Build every row now but keep it invisible, so the page does not jump around
  // as the rows appear.
  function makeReportRows(newState) {
    var today = newState.today;
    // The weather has no number to count, which is what null stands for.
    var rows = [
      { icon: WEATHER[newState.weather] || '🌈', value: null, label: newState.weather_name },
      { icon: '🎟️', value: today.guests, label: 'Guests' },
      { icon: '💰', value: today.money, label: 'Money' },
      { icon: '⭐', value: today.xp, label: 'Stars' },
      { icon: '📝', value: today.words, label: 'Words' },
      { icon: '🔧', value: today.fixed, label: 'Fixed' },
      { icon: '🏆', value: newState.levels_gained, label: 'Levels' }
    ];
    var rowsBox = byId('rows');
    rowsBox.textContent = '';
    return rows.map(function (rowInfo) {
      var row = makeElement('div', 'row');
      row.appendChild(makeElement('div', 'face', rowInfo.icon));
      var number = makeElement('b', '', rowInfo.value === null ? '' : 0);
      row.appendChild(number);
      row.appendChild(makeElement('small', '', rowInfo.label));
      rowsBox.appendChild(row);
      return { row: row, number: number, value: rowInfo.value };
    });
  }

  function showCell(cell, step, stepCount) {
    cell.row.classList.add('show');
    if (cell.value !== null) cell.number.textContent = Math.round(cell.value * step / stepCount);
  }

  // Reveal the rows one by one, each counting up to its number. The whole show is
  // planned in advance, one timer per change, so it is certain to end. Changing
  // everything in a plain loop would be over before the browser drew any of it.
  function playReport(cells) {
    var delay = 0;
    stopReportTimers();
    cells.forEach(function (cell) {
      // Nothing to count for a zero or for the weather, so use a single step.
      var stepCount = cell.value ? COUNT_STEPS : 1;
      for (var step = 1; step <= stepCount; step++) {
        // setTimeout hands these extra values to showCell when the time comes.
        reportTimers.push(setTimeout(showCell, delay, cell, step, stepCount));
        delay += step < stepCount ? 60 : 250;
      }
    });
    reportTimers.push(setTimeout(function () { byId('sun-button').classList.remove('wait'); }, delay));
  }

  function drawReport(newState) {
    if (newState.phase !== 'report') {
      byId('report').hidden = true;
      reportDay = 0;
      stopReportTimers();
      return;
    }
    if (reportDay === newState.day) return; // already on screen
    reportDay = newState.day;
    // The day is over, so the server would refuse these words anyway.
    pendingWords = 0;

    setText(byId('stars'), '🌟'.repeat(newState.today.stars));
    var cells = makeReportRows(newState);
    // The sun button waits until the end, so she gets to see her whole report.
    byId('sun-button').classList.add('wait');
    byId('report').hidden = false;
    playReport(cells);
  }

  byId('sun-button').addEventListener('click', function () { doAction('next-day', {}); });

  // ---- Word doc ----

  var page = byId('page');
  var caret = byId('caret');
  var shownWords = []; // oldest first, so we know which one to remove
  var paragraph = null; // null means the next word starts a new paragraph
  var wordsLeftInSentence = 0;
  var sentencesLeftInParagraph = 0;
  var startsSentence = true;
  var scrollPlanned = false;

  function makeWord() {
    var knownWords = state.known_words || [];
    if (knownWords.length && Math.random() < state.known_word_chance) {
      // Shown exactly as written in the config, so it looks the way she learned it.
      var knownElement = makeElement('span', 'known', pickRandom(knownWords));
      knownElement.style.color = pickRandom(COLORS);
      return knownElement;
    }
    var word = pickRandom(LOREM);
    return makeElement('span', '', startsSentence ? word.charAt(0).toUpperCase() + word.slice(1) : word);
  }

  function removeOldestWord() {
    var oldestWord = shownWords.shift();
    var oldestParagraph = oldestWord.parentNode;
    oldestParagraph.removeChild(oldestWord);
    // An empty paragraph would still take up space.
    if (!oldestParagraph.firstChild) oldestParagraph.parentNode.removeChild(oldestParagraph);
  }

  // Scrolling is slow on old computers. However many keys she hits at once, this
  // scrolls only once each time the screen is drawn.
  function planScroll() {
    if (scrollPlanned) return;
    scrollPlanned = true;
    requestAnimationFrame(function () {
      scrollPlanned = false;
      page.scrollTop = page.scrollHeight;
    });
  }

  // Any key adds a whole word, so random key presses turn into a page that looks
  // like real grown-up work.
  function addWord() {
    if (!paragraph) {
      paragraph = makeElement('p');
      page.appendChild(paragraph);
      sentencesLeftInParagraph = randomBetween(3, 5);
    }
    if (wordsLeftInSentence === 0) {
      wordsLeftInSentence = randomBetween(5, 12);
      startsSentence = true;
    }

    var wordElement = makeWord();
    startsSentence = false;
    wordsLeftInSentence--;

    // The period is listed three times to make it the most common ending.
    var punctuation = '';
    if (wordsLeftInSentence === 0) punctuation = pickRandom(['.', '.', '.', '!', '?']);
    else if (Math.random() < 0.08) punctuation = ',';
    wordElement.textContent += punctuation + ' ';
    paragraph.appendChild(wordElement);
    // Adding an element that is already on the page moves it, so this keeps the
    // blinking cursor behind the newest word.
    paragraph.appendChild(caret);
    shownWords.push(wordElement);
    if (wordsLeftInSentence === 0 && --sentencesLeftInParagraph === 0) paragraph = null;

    if (shownWords.length > MAX_WORDS_ON_PAGE) removeOldestWord();
    planScroll();
    pendingWords++;
    drawPayoutBar();
  }

  // Keys that do not write anything, or that a grown-up may need, such as F5 to
  // reload and the volume keys.
  var NOT_TYPING = /^(Shift|Control|Alt|AltGraph|Meta|OS|CapsLock|NumLock|ScrollLock|Fn|FnLock|F5|F11|F12|Power|Sleep|WakeUp|(Audio|Media|Brightness|Launch|Browser|Keyboard).*)$/;
  // Shortcuts that would pop up a dialog or panel. Reload and the rest stay usable.
  var BLOCKED_SHORTCUTS = 'abdefghjopsu';

  // Stops the browser from reacting to a key, and tells whether it is typing.
  function handleKey(event) {
    if (event.ctrlKey || event.metaKey || event.altKey) {
      var isBlocked = BLOCKED_SHORTCUTS.indexOf(String(event.key).toLowerCase()) >= 0;
      if (!event.shiftKey && !event.altKey && isBlocked) event.preventDefault();
      return false;
    }
    if (NOT_TYPING.test(event.key)) return false;
    // Also stops Enter and Space from pressing a button.
    event.preventDefault();
    return true;
  }
  // The "true" at the end lets us see each key before anything else on the page.
  // Repeats are ignored so that leaning on a key does not earn money.
  window.addEventListener('keydown', function (event) {
    if (handleKey(event) && !event.repeat && state && state.phase === 'day') addWord();
  }, true);
  // Browsers press a button when Space is let go, so keyup needs blocking too.
  window.addEventListener('keyup', handleKey, true);
  // The right-click menu is full of words, and some of them leave the game.
  document.addEventListener('contextmenu', function (event) { event.preventDefault(); });

  // ---- Taskbar ----

  // Just for fun. Broken animals are skipped because they are already shaking.
  byId('zoo-button').addEventListener('click', function () {
    // Older browsers have no forEach on this kind of list, so borrow the array one.
    Array.prototype.forEach.call(document.querySelectorAll('#zoo .face:not(.shake)'), function (face) { hop(face); });
  });

  // Older Safari only knows the names that start with "webkit", so try both.
  // The .call is needed because these functions must know what they belong to.
  byId('full-button').addEventListener('click', function () {
    var root = document.documentElement;
    var enterFullscreen = root.requestFullscreen || root.webkitRequestFullscreen;
    var exitFullscreen = document.exitFullscreen || document.webkitExitFullscreen;
    if (document.fullscreenElement || document.webkitFullscreenElement) exitFullscreen.call(document);
    else if (enterFullscreen) enterFullscreen.call(root);
  });

  // Ask right away, so she does not look at an empty zoo for the first second.
  poll();
})();
