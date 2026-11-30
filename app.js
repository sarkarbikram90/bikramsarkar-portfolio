(function () {
  'use strict';

  var html = document.documentElement;
  var prefersReducedMotion = window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches;

  // ---------------------------------------------------------------------------
  // 1. Theme Toggle (synced with theme-init.js)
  // ---------------------------------------------------------------------------
  var themeToggle = document.getElementById('themeToggle');
  function syncThemeButton(theme) {
    if (!themeToggle) return;
    var label = theme === 'dark' ? 'Switch to light theme' : 'Switch to dark theme';
    themeToggle.setAttribute('aria-label', label);
    themeToggle.setAttribute('title', label);
    themeToggle.setAttribute('aria-pressed', theme === 'light' ? 'true' : 'false');
  }

  syncThemeButton(html.getAttribute('data-theme') || 'dark');

  if (themeToggle) {
    themeToggle.addEventListener('click', function () {
      var current = html.getAttribute('data-theme') === 'light' ? 'light' : 'dark';
      var next = current === 'dark' ? 'light' : 'dark';
      html.setAttribute('data-theme', next);
      try {
        localStorage.setItem('theme', next);
      } catch (_) {}
      syncThemeButton(next);
    });
  }

  // ---------------------------------------------------------------------------
  // 2. Accessible CSS-Class Mobile Navigation Drawer
  // ---------------------------------------------------------------------------
  var mobileMenuBtn = document.getElementById('mobileMenuBtn');
  var navLinks = document.getElementById('primaryNavLinks');

  function setMenuOpen(open) {
    if (!mobileMenuBtn || !navLinks) return;
    navLinks.classList.toggle('is-open', open);
    mobileMenuBtn.setAttribute('aria-expanded', open ? 'true' : 'false');
    mobileMenuBtn.textContent = open ? '✕' : '☰';
  }

  if (mobileMenuBtn && navLinks) {
    mobileMenuBtn.addEventListener('click', function () {
      var isOpen = navLinks.classList.contains('is-open');
      setMenuOpen(!isOpen);
    });

    navLinks.querySelectorAll('a').forEach(function (link) {
      link.addEventListener('click', function () {
        if (navLinks.classList.contains('is-open')) {
          setMenuOpen(false);
        }
      });
    });

    document.addEventListener('keydown', function (e) {
      if (e.key === 'Escape' && navLinks.classList.contains('is-open')) {
        setMenuOpen(false);
        mobileMenuBtn.focus();
      }
    });

    document.addEventListener('click', function (e) {
      if (!navLinks.classList.contains('is-open')) return;
      if (!navLinks.contains(e.target) && !mobileMenuBtn.contains(e.target)) {
        setMenuOpen(false);
      }
    });

    window.addEventListener('resize', function () {
      if (window.innerWidth > 1024 && navLinks.classList.contains('is-open')) {
        setMenuOpen(false);
      }
    });
  }

  // ---------------------------------------------------------------------------
  // 3. Safe Smooth Anchor Scrolling (fixes '#' selector crash)
  // ---------------------------------------------------------------------------
  document.querySelectorAll('a[href^="#"]').forEach(function (anchor) {
    anchor.addEventListener('click', function (e) {
      var href = anchor.getAttribute('href');
      if (!href) return;
      if (href === '#' || href === '#top') {
        e.preventDefault();
        window.scrollTo({ top: 0, behavior: prefersReducedMotion ? 'auto' : 'smooth' });
        return;
      }
      var target = document.getElementById(href.slice(1));
      if (target) {
        e.preventDefault();
        target.scrollIntoView({ behavior: prefersReducedMotion ? 'auto' : 'smooth' });
      }
    });
  });

  // ---------------------------------------------------------------------------
  // 4. Below-the-Fold Scroll Reveal (graceful fallback for reduced motion)
  // ---------------------------------------------------------------------------
  var revealNodes = document.querySelectorAll('.reveal');
  if (prefersReducedMotion || typeof IntersectionObserver !== 'function') {
    revealNodes.forEach(function (el) { el.classList.add('visible'); });
  } else {
    var observer = new IntersectionObserver(function (entries) {
      entries.forEach(function (entry) {
        if (entry.isIntersecting) {
          entry.target.classList.add('visible');
          observer.unobserve(entry.target);
        }
      });
    }, { threshold: 0.08, rootMargin: '0px 0px -40px 0px' });

    revealNodes.forEach(function (el) { observer.observe(el); });
  }

  // ---------------------------------------------------------------------------
  // 5. PortfolioOps Interactive Architecture Tabs (ARIA tablist + keyboard)
  // ---------------------------------------------------------------------------
  var tabButtons = Array.prototype.slice.call(document.querySelectorAll('[data-arch-tab]'));
  var tabPanels = Array.prototype.slice.call(document.querySelectorAll('[data-arch-panel]'));

  function activateTab(tabId, moveFocus) {
    tabButtons.forEach(function (btn) {
      var selected = btn.getAttribute('data-arch-tab') === tabId;
      btn.setAttribute('aria-selected', selected ? 'true' : 'false');
      btn.setAttribute('tabindex', selected ? '0' : '-1');
      if (selected && moveFocus) {
        btn.focus();
      }
    });
    tabPanels.forEach(function (panel) {
      var match = panel.getAttribute('data-arch-panel') === tabId;
      panel.hidden = !match;
    });
  }

  tabButtons.forEach(function (btn, idx) {
    btn.addEventListener('click', function () {
      activateTab(btn.getAttribute('data-arch-tab'), false);
    });
    btn.addEventListener('keydown', function (e) {
      if (e.key === 'ArrowRight') {
        e.preventDefault();
        var next = tabButtons[(idx + 1) % tabButtons.length];
        activateTab(next.getAttribute('data-arch-tab'), true);
      } else if (e.key === 'ArrowLeft') {
        e.preventDefault();
        var prev = tabButtons[(idx - 1 + tabButtons.length) % tabButtons.length];
        activateTab(prev.getAttribute('data-arch-tab'), true);
      } else if (e.key === 'Home') {
        e.preventDefault();
        activateTab(tabButtons[0].getAttribute('data-arch-tab'), true);
      } else if (e.key === 'End') {
        e.preventDefault();
        activateTab(tabButtons[tabButtons.length - 1].getAttribute('data-arch-tab'), true);
      }
    });
  });

  // ---------------------------------------------------------------------------
  // 6. Project Category Filter Pills
  // ---------------------------------------------------------------------------
  var filterButtons = Array.prototype.slice.call(document.querySelectorAll('[data-project-filter]'));
  var projectCards = Array.prototype.slice.call(document.querySelectorAll('[data-project-group]'));
  var filterStatus = document.getElementById('projectFilterStatus');

  filterButtons.forEach(function (btn) {
    btn.addEventListener('click', function () {
      var filter = btn.getAttribute('data-project-filter');
      var visibleCount = 0;

      filterButtons.forEach(function (b) {
        b.setAttribute('aria-pressed', b === btn ? 'true' : 'false');
      });

      projectCards.forEach(function (card) {
        var groups = (card.getAttribute('data-project-group') || '').split(/\s+/);
        var show = filter === 'all' || groups.indexOf(filter) !== -1;
        card.hidden = !show;
        if (show) {
          visibleCount += 1;
          card.classList.add('visible');
        }
      });

      if (filterStatus) {
        filterStatus.textContent = 'Showing ' + visibleCount + ' project' + (visibleCount === 1 ? '' : 's') + '.';
      }
    });
  });

  // ---------------------------------------------------------------------------
  // 7. Click-to-Copy Contact Actions with Accessible Toast
  // ---------------------------------------------------------------------------
  var toastEl = document.getElementById('copyToast');
  var toastTimer = null;

  function showToast(message) {
    if (!toastEl) return;
    toastEl.textContent = message;
    toastEl.classList.add('is-visible');
    if (toastTimer) clearTimeout(toastTimer);
    toastTimer = setTimeout(function () {
      toastEl.classList.remove('is-visible');
    }, 2600);
  }

  document.querySelectorAll('[data-copy-text]').forEach(function (btn) {
    btn.addEventListener('click', function () {
      var text = btn.getAttribute('data-copy-text');
      var label = btn.getAttribute('data-copy-label') || 'Copied';
      if (!text) return;

      if (navigator.clipboard && typeof navigator.clipboard.writeText === 'function') {
        navigator.clipboard.writeText(text).then(function () {
          showToast(label + ' copied to clipboard');
        }).catch(function () {
          showToast('Copy failed — use ' + text);
        });
      } else {
        showToast(text);
      }
    });
  });

  // ---------------------------------------------------------------------------
  // 8. Active Section Scroll-Spy & Back-to-Top Button
  // ---------------------------------------------------------------------------
  var navSectionLinks = Array.prototype.slice.call(document.querySelectorAll('#primaryNavLinks a[href^="#"]'));
  var trackedSections = navSectionLinks
    .map(function (link) {
      var id = link.getAttribute('href').slice(1);
      var sec = document.getElementById(id);
      return sec ? { id: id, link: link, el: sec } : null;
    })
    .filter(Boolean);

  if (trackedSections.length > 0 && typeof IntersectionObserver === 'function') {
    var setActiveNav = function (activeId) {
      trackedSections.forEach(function (item) {
        var match = item.id === activeId;
        item.link.classList.toggle('is-active', match);
        if (match) {
          item.link.setAttribute('aria-current', 'location');
        } else {
          item.link.removeAttribute('aria-current');
        }
      });
    };

    var spyObserver = new IntersectionObserver(function (entries) {
      entries.forEach(function (entry) {
        if (entry.isIntersecting) {
          setActiveNav(entry.target.id);
        }
      });
    }, { rootMargin: '-35% 0px -55% 0px', threshold: 0 });

    trackedSections.forEach(function (item) { spyObserver.observe(item.el); });
  }

  var backToTopBtn = document.getElementById('backToTop');
  if (backToTopBtn) {
    var updateBackToTop = function () {
      backToTopBtn.classList.toggle('is-visible', window.scrollY > 600);
    };
    window.addEventListener('scroll', updateBackToTop, { passive: true });
    updateBackToTop();

    backToTopBtn.addEventListener('click', function () {
      window.scrollTo({ top: 0, behavior: prefersReducedMotion ? 'auto' : 'smooth' });
    });
  }

  // ---------------------------------------------------------------------------
  // 9. Experience Expand/Collapse All Domains Toggle
  // ---------------------------------------------------------------------------
  var toggleAllExpBtn = document.getElementById('toggleAllExperience');
  var resolveBox = document.getElementById('resolveSubsections');
  if (toggleAllExpBtn && resolveBox) {
    var detailEls = Array.prototype.slice.call(resolveBox.querySelectorAll('details'));
    var syncExpToggle = function () {
      var allOpen = detailEls.every(function (d) { return d.open; });
      toggleAllExpBtn.textContent = allOpen ? 'Collapse all 5 domains' : 'Expand all 5 domains';
      toggleAllExpBtn.setAttribute('aria-expanded', allOpen ? 'true' : 'false');
    };

    syncExpToggle();
    detailEls.forEach(function (d) { d.addEventListener('toggle', syncExpToggle); });

    toggleAllExpBtn.addEventListener('click', function () {
      var shouldOpen = !detailEls.every(function (d) { return d.open; });
      detailEls.forEach(function (d) { d.open = shouldOpen; });
      syncExpToggle();
    });
  }

  // ---------------------------------------------------------------------------
  // 10. Native <dialog> Keyboard Command Palette (⌘K / Ctrl+K)
  // ---------------------------------------------------------------------------
  var cmdPalette = document.getElementById('cmdPalette');
  var cmdTrigger = document.getElementById('cmdTrigger');
  var cmdClose = document.getElementById('cmdClose');
  var cmdInput = document.getElementById('cmdInput');
  var cmdEmpty = document.getElementById('cmdEmpty');
  var cmdItems = Array.prototype.slice.call(document.querySelectorAll('.cmd-item'));
  var selectedIdx = 0;

  function visibleCmdItems() {
    return cmdItems.filter(function (btn) {
      return btn.parentElement && !btn.parentElement.hidden;
    });
  }

  function highlightCmd(index) {
    var list = visibleCmdItems();
    cmdItems.forEach(function (btn) { btn.classList.remove('is-selected'); });
    if (list.length === 0) {
      selectedIdx = -1;
      return;
    }
    selectedIdx = ((index % list.length) + list.length) % list.length;
    list[selectedIdx].classList.add('is-selected');
    list[selectedIdx].scrollIntoView({ block: 'nearest' });
  }

  function filterCommands(query) {
    var q = (query || '').trim().toLowerCase();
    var matches = 0;
    cmdItems.forEach(function (btn) {
      var hay = (btn.textContent + ' ' + (btn.getAttribute('data-cmd-keywords') || '')).toLowerCase();
      var show = !q || hay.indexOf(q) !== -1;
      if (btn.parentElement) btn.parentElement.hidden = !show;
      if (show) matches += 1;
    });
    if (cmdEmpty) cmdEmpty.hidden = matches > 0;
    highlightCmd(0);
  }

  function openPalette() {
    if (!cmdPalette || typeof cmdPalette.showModal !== 'function') return;
    if (cmdPalette.open) return;
    if (cmdInput) cmdInput.value = '';
    filterCommands('');
    cmdPalette.showModal();
    if (cmdInput) cmdInput.focus();
  }

  function executeCommand(btn) {
    if (!btn) return;
    var type = btn.getAttribute('data-cmd-type');
    var target = btn.getAttribute('data-cmd-target');
    if (cmdPalette && cmdPalette.open) cmdPalette.close();

    if (type === 'section' && target) {
      var sec = document.getElementById(target);
      if (sec) sec.scrollIntoView({ behavior: prefersReducedMotion ? 'auto' : 'smooth' });
    } else if (type === 'copy' && target) {
      if (navigator.clipboard && typeof navigator.clipboard.writeText === 'function') {
        navigator.clipboard.writeText(target).then(function () {
          showToast('Email copied to clipboard');
        }).catch(function () {
          showToast(target);
        });
      }
    } else if (type === 'theme' && themeToggle) {
      themeToggle.click();
    } else if (type === 'download' && target) {
      var a = document.createElement('a');
      a.href = target;
      a.download = target;
      a.click();
    } else if (type === 'external' && target) {
      window.open(target, '_blank', 'noopener,noreferrer');
    }
  }

  if (cmdPalette) {
    if (cmdTrigger) cmdTrigger.addEventListener('click', openPalette);
    if (cmdClose) cmdClose.addEventListener('click', function () { cmdPalette.close(); });

    cmdPalette.addEventListener('click', function (e) {
      if (e.target === cmdPalette) cmdPalette.close();
    });

    if (cmdInput) {
      cmdInput.addEventListener('input', function () { filterCommands(cmdInput.value); });
      cmdInput.addEventListener('keydown', function (e) {
        if (e.key === 'ArrowDown') {
          e.preventDefault();
          highlightCmd(selectedIdx + 1);
        } else if (e.key === 'ArrowUp') {
          e.preventDefault();
          highlightCmd(selectedIdx - 1);
        } else if (e.key === 'Enter') {
          var list = visibleCmdItems();
          if (selectedIdx >= 0 && list[selectedIdx]) {
            e.preventDefault();
            executeCommand(list[selectedIdx]);
          }
        }
      });
    }

    cmdItems.forEach(function (btn) {
      btn.addEventListener('click', function () { executeCommand(btn); });
    });

    document.addEventListener('keydown', function (e) {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        if (cmdPalette.open) {
          cmdPalette.close();
        } else {
          openPalette();
        }
      }
    });
  }

  // ---------------------------------------------------------------------------
  // 11. Privacy-First Same-Origin Visitor Analytics Beacon (Zero Cookies)
  // ---------------------------------------------------------------------------
  if (typeof navigator.sendBeacon === 'function') {
    var sendEvent = function (eventType, pagePath) {
      try {
        var payload = JSON.stringify({
          event_type: eventType,
          page_path: pagePath || window.location.pathname || '/',
          referrer: document.referrer || ''
        });
        navigator.sendBeacon('/api/v1/events', new Blob([payload], { type: 'application/json' }));
      } catch (_) {}
    };

    sendEvent('page_view');

    document.querySelectorAll('a[href$=".pdf"]').forEach(function (link) {
      link.addEventListener('click', function () {
        sendEvent('resume_download', '/Bikram_Sarkar_DevOps_SRE_Resume.pdf');
      });
    });

    document.querySelectorAll('a[data-track-outbound]').forEach(function (link) {
      link.addEventListener('click', function () {
        var slug = link.getAttribute('data-track-outbound');
        if (slug) {
          sendEvent('outbound_click', '/outbound/' + slug);
        }
      });
    });
  }
})();
