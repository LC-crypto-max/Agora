(() => {
  'use strict';

  const FETCH_HEADERS = {
    'X-Requested-With': 'fetch',
    'Accept': 'application/json',
  };

  // ---------- Toast feedback ----------
  function toast(message, type = 'ok') {
    const root = document.getElementById('toast-root');
    if (!root || !message) return;
    const item = document.createElement('div');
    item.className = `toast toast-${type}`;
    item.textContent = message;
    root.appendChild(item);
    window.setTimeout(() => {
      item.classList.add('toast-leave');
      window.setTimeout(() => item.remove(), 220);
    }, 2800);
  }

  // ---------- Theme Toggle (Dark / Light) ----------
  function persistThemeCookie(theme) {
    const secure = window.location.protocol === 'https:' ? '; Secure' : '';
    document.cookie = `agora_theme=${theme}; path=/; max-age=31536000; SameSite=Lax${secure}`;
    const meta = document.querySelector('meta[name="theme-color"]');
    if (meta) {
      meta.setAttribute('content', theme === 'dark' ? '#0b1120' : '#2446c8');
    }
  }

  function initTheme() {
    const saved = localStorage.getItem('agora:theme');
    if (saved === 'dark' || saved === 'light') {
      document.documentElement.dataset.theme = saved;
      persistThemeCookie(saved);
    } else if (document.documentElement.dataset.theme === 'dark' || document.documentElement.dataset.theme === 'light') {
      localStorage.setItem('agora:theme', document.documentElement.dataset.theme);
    } else if (window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches) {
      document.documentElement.dataset.theme = 'dark';
      persistThemeCookie('dark');
    }
    document.querySelectorAll('[data-theme-toggle]').forEach(btn => {
      btn.addEventListener('click', toggleTheme);
    });
  }

  function toggleTheme() {
    const next = document.documentElement.dataset.theme === 'dark' ? 'light' : 'dark';
    document.documentElement.dataset.theme = next;
    localStorage.setItem('agora:theme', next);
    persistThemeCookie(next);
    toast(next === 'dark' ? '已切换至深色模式' : '已切换至浅色模式');
  }

  // ---------- Native <dialog> helpers ----------
  function initDialogs() {
    document.querySelectorAll('[data-open-dialog]').forEach(btn => {
      btn.addEventListener('click', () => {
        const dlg = document.getElementById(btn.dataset.openDialog);
        if (dlg && typeof dlg.showModal === 'function') dlg.showModal();
      });
    });
    document.querySelectorAll('[data-close-dialog]').forEach(btn => {
      btn.addEventListener('click', () => {
        const dlg = document.getElementById(btn.dataset.closeDialog);
        if (dlg) dlg.close();
      });
    });
    document.querySelectorAll('dialog.modal-dialog').forEach(dlg => {
      dlg.addEventListener('click', e => {
        if (e.target === dlg) dlg.close();
      });
    });
  }

  // ---------- High-Frequency Optimistic Likes (Post & Comment) ----------
  function initAjaxLikes() {
    document.addEventListener('submit', async e => {
      const form = e.target.closest('form[data-ajax-like]');
      if (!form) return;
      e.preventDefault();
      const btn = form.querySelector('button[type="submit"]');
      if (!btn || btn.disabled) return;
      btn.disabled = true;
      btn.classList.add('pulse-pop');
      try {
        const resp = await fetch(form.action, { method: 'POST', headers: FETCH_HEADERS });
        if (resp.status === 401) {
          toast('请先登录后再点赞', 'err');
          return;
        }
        if (!resp.ok) throw new Error('like failed');
        const data = await resp.json();
        const cntEl = btn.querySelector('[data-like-count]');
        const lblEl = btn.querySelector('[data-like-label]');
        if (cntEl) cntEl.textContent = String(data.like_count);
        if (lblEl) lblEl.textContent = data.liked ? '已赞' : '点赞';
        if (btn.classList.contains('btn')) {
          btn.classList.toggle('btn-primary', Boolean(data.liked));
          btn.classList.toggle('btn-ghost', !data.liked);
        } else {
          btn.classList.toggle('active', Boolean(data.liked));
        }
      } catch {
        toast('点赞失败，请重试', 'err');
      } finally {
        btn.disabled = false;
        window.setTimeout(() => btn.classList.remove('pulse-pop'), 260);
      }
    });
  }

  // ---------- Zero-Reload Bookmarks ----------
  function initAjaxBookmarks() {
    document.addEventListener('submit', async e => {
      const form = e.target.closest('form[data-ajax-bookmark]');
      if (!form) return;
      e.preventDefault();
      const btn = form.querySelector('button[type="submit"]');
      if (!btn || btn.disabled) return;
      btn.disabled = true;
      try {
        const resp = await fetch(form.action, { method: 'POST', headers: FETCH_HEADERS });
        if (!resp.ok) throw new Error();
        const data = await resp.json();
        const cntEl = btn.querySelector('[data-bm-count]');
        const lblEl = btn.querySelector('[data-bm-label]');
        if (cntEl) cntEl.textContent = String(data.bookmark_count);
        if (lblEl) lblEl.textContent = data.bookmarked ? '已收藏' : '收藏';
        btn.classList.toggle('btn-primary', Boolean(data.bookmarked));
        btn.classList.toggle('btn-ghost', !data.bookmarked);
        toast(data.bookmarked ? '已加入收藏夹' : '已取消收藏');
      } catch {
        toast('收藏操作失败', 'err');
      } finally {
        btn.disabled = false;
      }
    });
  }

  // ---------- Multi-Emoji Reactions ----------
  function initAjaxReactions() {
    document.addEventListener('submit', async e => {
      const form = e.target.closest('form[data-ajax-react]');
      if (!form) return;
      e.preventDefault();
      const btn = form.querySelector('button[type="submit"]');
      if (!btn || btn.disabled) return;
      btn.disabled = true;
      btn.classList.add('pulse-pop');
      try {
        const body = new URLSearchParams(new FormData(form));
        const resp = await fetch(form.action, {
          method: 'POST',
          headers: { ...FETCH_HEADERS, 'Content-Type': 'application/x-www-form-urlencoded' },
          body,
        });
        if (!resp.ok) throw new Error();
        const data = await resp.json();
        const bar = form.closest('[data-reaction-bar]');
        if (bar && Array.isArray(data.reactions)) {
          data.reactions.forEach(item => {
            const chip = bar.querySelector(`button[data-emoji="${item.emoji}"]`);
            if (!chip) return;
            chip.classList.toggle('active', Boolean(item.reacted_by_viewer));
            chip.classList.toggle('zero-react', item.count === 0);
            const cnt = chip.querySelector('.reaction-cnt');
            if (cnt) cnt.textContent = String(item.count);
          });
        }
      } catch {
        toast('表态操作失败', 'err');
      } finally {
        btn.disabled = false;
        window.setTimeout(() => btn.classList.remove('pulse-pop'), 260);
      }
    });
  }

  // ---------- Tieba Daily Check-In ----------
  function initCheckIn() {
    const form = document.querySelector('form[data-ajax-checkin]');
    if (!form) return;
    form.addEventListener('submit', async e => {
      e.preventDefault();
      const btn = document.getElementById('checkin-submit-btn');
      if (!btn || btn.disabled) return;
      btn.disabled = true;
      try {
        const resp = await fetch(form.action, { method: 'POST', headers: FETCH_HEADERS });
        if (!resp.ok) throw new Error();
        const data = await resp.json();
        const res = data.result;
        const lv = data.level;
        const lvBadge = document.getElementById('checkin-lv-badge');
        const streakEl = document.getElementById('checkin-streak');
        const xpText = document.getElementById('checkin-xp-text');
        const xpMeter = document.getElementById('checkin-xp-meter');
        if (lvBadge && lv) {
          lvBadge.textContent = `Lv.${lv.level} ${lv.title}`;
          lvBadge.className = `lv-badge lv-tier-${lv.tier}`;
        }
        if (streakEl && res) streakEl.textContent = `连续 ${res.streak} 天`;
        if (xpText && lv) {
          xpText.textContent = lv.is_max ? `${lv.xp} XP (满级)` : `${lv.xp} XP / ${lv.next_min} XP`;
        }
        if (xpMeter && lv) xpMeter.value = lv.progress_pct;
        btn.textContent = '✓ 今日已签到';
        btn.classList.remove('btn-primary');
        btn.classList.add('btn-ghost');
        if (res.already_checked_in) {
          toast('今天已经签过到啦！');
        } else {
          toast(`签到成功！+${res.xp_gained} XP，已连续签到 ${res.streak} 天`);
        }
      } catch {
        btn.disabled = false;
        toast('签到失败，请稍后重试', 'err');
      }
    });
  }

  // ---------- Follow Author ----------
  function initAjaxFollow() {
    document.addEventListener('submit', async e => {
      const form = e.target.closest('form[data-ajax-follow]');
      if (!form) return;
      e.preventDefault();
      const btn = form.querySelector('button[type="submit"]');
      if (!btn || btn.disabled) return;
      btn.disabled = true;
      try {
        const resp = await fetch(form.action, { method: 'POST', headers: FETCH_HEADERS });
        const data = await resp.json().catch(() => ({}));
        if (resp.status === 429) {
          toast(data.error || '操作有点频繁，请稍候再试', 'warn');
          return;
        }
        if (!resp.ok) {
          toast(data.error || '关注操作失败', 'err');
          return;
        }
        const lbl = btn.querySelector('[data-follow-label]');
        if (lbl) lbl.textContent = data.following ? '已关注' : '＋ 关注';
        btn.classList.toggle('btn-ghost', Boolean(data.following));
        btn.classList.toggle('btn-primary', !data.following);
        document.querySelectorAll('[data-follower-count]').forEach(el => {
          el.textContent = String(data.follower_count);
        });
        toast(data.following ? '已关注该作者' : '已取消关注');
      } catch {
        toast('关注操作失败', 'err');
      } finally {
        btn.disabled = false;
      }
    });
  }

  // ---------- Interactive Poll Voting ----------
  function initAjaxPolls() {
    document.addEventListener('submit', async e => {
      const form = e.target.closest('form[data-ajax-poll]');
      if (!form) return;
      e.preventDefault();
      const box = form.closest('[data-poll-box]');
      try {
        const body = new URLSearchParams(new FormData(form));
        const resp = await fetch(form.action, {
          method: 'POST',
          headers: { ...FETCH_HEADERS, 'Content-Type': 'application/x-www-form-urlencoded' },
          body,
        });
        if (!resp.ok) throw new Error();
        const data = await resp.json();
        if (box && data.poll) renderPollState(box, data.poll);
        toast('投票已记录');
      } catch {
        toast('投票失败，请重试', 'err');
      }
    });
  }

  function renderPollState(box, poll) {
    const totalEl = box.querySelector('[data-poll-total]');
    if (totalEl) totalEl.textContent = `共 ${poll.total_votes} 人参与`;
    (poll.options || []).forEach(opt => {
      const row = box.querySelector(`.poll-option-row[data-option-id="${opt.id}"]`);
      if (!row) return;
      const voted = poll.viewer_option_id === opt.id;
      row.classList.toggle('voted', voted);
      const lbl = row.querySelector('.poll-label');
      const pct = row.querySelector('.poll-pct');
      const bar = row.querySelector('progress');
      if (lbl) lbl.textContent = (voted ? '✓ ' : '') + opt.label;
      if (pct) pct.textContent = `${opt.percent}% (${opt.vote_count})`;
      if (bar) bar.value = opt.percent;
    });
  }

  // ---------- Tieba Floor-in-Floor Sub-Reply Toggles ----------
  function initSubReplies() {
    document.addEventListener('click', e => {
      const toggleBtn = e.target.closest('[data-toggle-subreply]');
      if (toggleBtn) {
        const form = document.getElementById(toggleBtn.dataset.toggleSubreply);
        if (!form) return;
        const subBox = form.closest('.sub-reply-box');
        if (subBox) subBox.classList.remove('hidden');
        form.classList.remove('hidden');
        const replyToInput = form.querySelector('[data-reply-to-input]');
        const textInput = form.querySelector('[data-subreply-input]');
        if (replyToInput) replyToInput.value = toggleBtn.dataset.replyUser || '';
        if (textInput) {
          if (toggleBtn.dataset.replyLabel) textInput.placeholder = toggleBtn.dataset.replyLabel + '…';
          textInput.focus();
        }
        return;
      }
      const expandBtn = e.target.closest('[data-expand-subs]');
      if (expandBtn) {
        const box = document.getElementById(expandBtn.dataset.expandSubs);
        if (!box) return;
        box.querySelectorAll('.sub-collapsed').forEach(el => el.classList.remove('hidden'));
        expandBtn.remove();
      }
    });
  }

  // ---------- Flarum Floating Composer + Discourse Quote-to-Reply ----------
  function initComposerAndQuotes() {
    const drawer = document.getElementById('floating-composer');
    const input = document.getElementById('floating-reply-input');
    const quoteBtn = document.getElementById('quote-float-btn');
    let pendingQuote = '';

    function openComposer(textToAppend) {
      if (!drawer || !input) {
        const fallback = document.getElementById('main-reply-textarea');
        if (fallback) {
          if (textToAppend) fallback.value = (fallback.value ? fallback.value + '\n\n' : '') + textToAppend + '\n\n';
          fallback.scrollIntoView({ behavior: 'smooth', block: 'center' });
          fallback.focus();
        }
        return;
      }
      drawer.classList.remove('hidden', 'minimized');
      if (textToAppend) {
        input.value = (input.value ? input.value.trimEnd() + '\n\n' : '') + textToAppend + '\n\n';
      }
      input.focus();
    }

    document.querySelectorAll('[data-open-composer]').forEach(btn => {
      btn.addEventListener('click', () => openComposer(''));
    });
    document.querySelectorAll('[data-minimize-composer]').forEach(btn => {
      btn.addEventListener('click', () => drawer && drawer.classList.toggle('minimized'));
    });
    document.querySelectorAll('[data-close-composer]').forEach(btn => {
      btn.addEventListener('click', () => drawer && drawer.classList.add('hidden'));
    });

    // Quick quote whole comment button
    document.addEventListener('click', e => {
      const btn = e.target.closest('[data-quote-comment]');
      if (!btn) return;
      const card = document.getElementById('comment-' + btn.dataset.quoteComment);
      if (!card) return;
      const bodyEl = card.querySelector('.comment-body');
      const snippet = (bodyEl ? bodyEl.textContent : '').trim().replace(/\s+/g, ' ').slice(0, 140);
      const quote = `> ${btn.dataset.quoteAuthor} (${btn.dataset.quoteFloor}): ${snippet}`;
      openComposer(quote);
    });

    // Discourse-style text selection quote popover
    if (quoteBtn) {
      document.addEventListener('selectionchange', () => {
        const sel = window.getSelection();
        if (!sel || sel.isCollapsed) {
          quoteBtn.classList.add('hidden');
          pendingQuote = '';
          return;
        }
        const text = sel.toString().trim();
        if (text.length < 3 || text.length > 400) {
          quoteBtn.classList.add('hidden');
          pendingQuote = '';
          return;
        }
        const anchorNode = sel.anchorNode && sel.anchorNode.nodeType === 1 ? sel.anchorNode : sel.anchorNode?.parentElement;
        const quotable = anchorNode && anchorNode.closest ? anchorNode.closest('[data-quotable="true"]') : null;
        if (!quotable) {
          quoteBtn.classList.add('hidden');
          pendingQuote = '';
          return;
        }
        const author = quotable.dataset.quoteAuthor || '';
        const floor = quotable.dataset.quoteFloor || '';
        pendingQuote = `> ${author} (${floor}): ${text.replace(/\n+/g, '\n> ')}`;
        quoteBtn.classList.remove('hidden');
      });

      quoteBtn.addEventListener('click', () => {
        if (!pendingQuote) return;
        const q = pendingQuote;
        quoteBtn.classList.add('hidden');
        window.getSelection()?.removeAllRanges();
        openComposer(q);
      });
    }

    window.__agoraOpenComposer = () => openComposer('');
  }

  // ---------- Markdown Toolbar, Live Server Preview, Drafts & @Mentions ----------
  function initEditorEnhancements() {
    // Toolbar buttons
    document.querySelectorAll('[data-md-toolbar]').forEach(bar => {
      const ta = document.getElementById(bar.dataset.mdToolbar);
      if (!ta) return;
      bar.addEventListener('click', e => {
        const btn = e.target.closest('button');
        if (!btn) return;
        const start = ta.selectionStart;
        const end = ta.selectionEnd;
        const selected = ta.value.slice(start, end) || '文本';
        let insert = '';
        if (btn.dataset.mdWrap) {
          const w = btn.dataset.mdWrap;
          insert = `${w}${selected}${w}`;
        } else if (btn.dataset.mdPrefix) {
          insert = `${btn.dataset.mdPrefix}${selected}`;
        } else if (btn.dataset.mdBlock === 'code') {
          insert = `\n\`\`\`go\n${selected}\n\`\`\`\n`;
        } else if (btn.dataset.mdBlock === 'table') {
          insert = `\n| 列 1 | 列 2 | 列 3 |\n| --- | --- | --- |\n| 内容 A | 内容 B | 内容 C |\n`;
        } else if ('mdWikilink' in btn.dataset) {
          insert = `[[${selected === '文本' ? '#1|参考主题' : selected}]]`;
        } else {
          return;
        }
        ta.setRangeText(insert, start, end, 'end');
        ta.focus();
        ta.dispatchEvent(new Event('input', { bubbles: true }));
      });
    });

    // Live server-rendered Markdown preview
    document.querySelectorAll('[data-preview-target]').forEach(btn => {
      btn.addEventListener('click', async () => {
        const ta = document.getElementById(btn.dataset.previewTarget);
        const out = document.getElementById(btn.dataset.previewOut);
        if (!ta || !out) return;
        if (!out.classList.contains('hidden') && out.dataset.lastSrc === ta.value) {
          out.classList.add('hidden');
          return;
        }
        out.classList.remove('hidden');
        out.textContent = '渲染预览中…';
        try {
          const resp = await fetch('/api/v1/preview', {
            method: 'POST',
            headers: { ...FETCH_HEADERS, 'Content-Type': 'application/json' },
            body: JSON.stringify({ body: ta.value }),
          });
          if (!resp.ok) throw new Error();
          const data = await resp.json();
          out.innerHTML = data.html || '<p class="muted">（空白内容）</p>';
          out.dataset.lastSrc = ta.value;
          injectCodeCopyButtons(out);
        } catch {
          out.textContent = '预览失败，请确认已登录。';
        }
      });
    });

    // LocalStorage draft auto-save
    document.querySelectorAll('form[data-draft-key]').forEach(form => {
      const key = 'agora:draft:' + form.dataset.draftKey;
      const ta = form.querySelector('textarea[name="body"]');
      const titleInput = form.querySelector('input[name="title"]');
      const statusEl = document.getElementById('draft-status');
      if (!ta) return;

      const savedRaw = localStorage.getItem(key);
      if (savedRaw && !ta.value.trim()) {
        try {
          const saved = JSON.parse(savedRaw);
          if (saved.body) ta.value = saved.body;
          if (titleInput && saved.title && !titleInput.value.trim()) titleInput.value = saved.title;
          if (statusEl) statusEl.textContent = '已恢复本地草稿';
        } catch {}
      }

      const save = () => {
        localStorage.setItem(key, JSON.stringify({
          title: titleInput ? titleInput.value : '',
          body: ta.value,
          ts: Date.now(),
        }));
        if (statusEl) statusEl.textContent = '草稿已自动保存';
      };
      ta.addEventListener('input', save);
      if (titleInput) titleInput.addEventListener('input', save);
      form.addEventListener('submit', () => localStorage.removeItem(key));
    });

    // @Mention Autocomplete
    const mentionTa = document.querySelector('[data-mention-input]');
    const mentionMenu = document.getElementById('mention-menu');
    if (mentionTa && mentionMenu) {
      let timer = null;
      mentionTa.addEventListener('input', () => {
        const pos = mentionTa.selectionStart;
        const before = mentionTa.value.slice(0, pos);
        const match = before.match(/(?:^|\s)@([a-zA-Z0-9_-]{1,20})$/);
        if (!match) {
          mentionMenu.classList.add('hidden');
          return;
        }
        const query = match[1];
        window.clearTimeout(timer);
        timer = window.setTimeout(async () => {
          try {
            const resp = await fetch('/api/v1/users/suggest?q=' + encodeURIComponent(query), { headers: FETCH_HEADERS });
            if (!resp.ok) return;
            const data = await resp.json();
            if (!data.users || data.users.length === 0) {
              mentionMenu.classList.add('hidden');
              return;
            }
            mentionMenu.innerHTML = '';
            data.users.forEach(u => {
              const item = document.createElement('button');
              item.type = 'button';
              item.className = 'mention-option';
              item.textContent = `@${u.username} · ${u.display_name}`;
              item.addEventListener('click', () => {
                const start = pos - query.length - 1;
                mentionTa.setRangeText(`@${u.username} `, start, pos, 'end');
                mentionMenu.classList.add('hidden');
                mentionTa.focus();
              });
              mentionMenu.appendChild(item);
            });
            mentionMenu.classList.remove('hidden');
          } catch {}
        }, 160);
      });
    }
  }

  // ---------- Code Block Copy Buttons ----------
  function injectCodeCopyButtons(scope = document) {
    scope.querySelectorAll('.markdown-body pre').forEach(pre => {
      if (pre.querySelector('.code-copy-btn')) return;
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = 'code-copy-btn';
      btn.textContent = '复制';
      btn.addEventListener('click', async () => {
        const code = pre.querySelector('code')?.textContent || pre.textContent;
        try {
          await navigator.clipboard.writeText(code);
          btn.textContent = '已复制 ✓';
          toast('代码已复制到剪贴板');
          window.setTimeout(() => { btn.textContent = '复制'; }, 1800);
        } catch {
          toast('复制失败', 'err');
        }
      });
      pre.appendChild(btn);
    });
  }

  // ---------- Discourse Timeline Scrubber & Article TOC Scroll-Spy ----------
  function initTimelineAndTOC() {
    const shell = document.querySelector('[data-post-detail]');
    if (!shell) return;
    const totalFloors = Number(shell.dataset.totalFloors || 1);
    const floors = Array.from(shell.querySelectorAll('[data-floor]'));
    const currentEl = document.getElementById('timeline-current');
    const pctEl = document.getElementById('timeline-pct');
    const barEl = document.getElementById('timeline-progress');

    if (floors.length > 0 && 'IntersectionObserver' in window) {
      const floorObserver = new IntersectionObserver(entries => {
        entries.forEach(entry => {
          if (!entry.isIntersecting) return;
          const fn = Number(entry.target.dataset.floor || 1);
          const idx = floors.indexOf(entry.target) + 1;
          const pct = Math.min(100, Math.round((idx / Math.max(1, floors.length)) * 100));
          if (currentEl) currentEl.textContent = `#${fn}楼 / 共 ${totalFloors} 楼`;
          if (pctEl) pctEl.textContent = `${pct}%`;
          if (barEl) barEl.value = pct;
        });
      }, { rootMargin: '-15% 0px -65% 0px' });
      floors.forEach(f => floorObserver.observe(f));
    }

    const jumpForm = document.querySelector('form[data-jump-floor]');
    if (jumpForm) {
      jumpForm.addEventListener('submit', e => {
        e.preventDefault();
        const val = Number(jumpForm.querySelector('input')?.value || 0);
        const target = document.getElementById(`floor-${val}`);
        if (target) {
          target.scrollIntoView({ behavior: 'smooth', block: 'center' });
        } else {
          toast(`未找到 #${val}楼`, 'err');
        }
      });
    }

    // TOC active heading spy
    const tocLinks = Array.from(document.querySelectorAll('[data-toc-target]'));
    if (tocLinks.length > 0 && 'IntersectionObserver' in window) {
      const headings = tocLinks.map(a => document.getElementById(a.dataset.tocTarget)).filter(Boolean);
      const tocObserver = new IntersectionObserver(entries => {
        entries.forEach(entry => {
          if (!entry.isIntersecting) return;
          tocLinks.forEach(a => a.classList.toggle('active', a.dataset.tocTarget === entry.target.id));
        });
      }, { rootMargin: '-10% 0px -75% 0px' });
      headings.forEach(h => tocObserver.observe(h));
    }
  }

  // ---------- Revisions Modal & Report Modal ----------
  function initModals() {
    document.querySelectorAll('[data-load-revisions]').forEach(btn => {
      btn.addEventListener('click', async () => {
        const postID = btn.dataset.loadRevisions;
        const dlg = document.getElementById('revisions-dialog');
        const body = document.getElementById('revisions-body');
        if (!dlg || !body) return;
        body.innerHTML = '<p class="muted">正在加载历史版本…</p>';
        dlg.showModal();
        try {
          const resp = await fetch(`/posts/${postID}/revisions`, { headers: FETCH_HEADERS });
          const data = await resp.json();
          if (!data.revisions || data.revisions.length === 0) {
            body.innerHTML = '<p class="muted">暂无编辑修订记录（当前为初版）。</p>';
            return;
          }
          body.innerHTML = '';
          data.revisions.forEach(r => {
            const card = document.createElement('div');
            card.className = 'revision-item';
            const head = document.createElement('div');
            head.className = 'revision-head';
            head.textContent = `${r.editor_display_name} · ${new Date(r.created_at).toLocaleString()} ${r.summary ? '— ' + r.summary : ''}`;
            const title = document.createElement('strong');
            title.textContent = r.title;
            const pre = document.createElement('pre');
            pre.className = 'revision-text';
            pre.textContent = r.body;
            card.append(head, title, pre);
            body.appendChild(card);
          });
        } catch {
          body.innerHTML = '<p class="muted">加载修订历史失败。</p>';
        }
      });
    });

    document.addEventListener('click', e => {
      const btn = e.target.closest('[data-report-target]');
      if (!btn) return;
      const dlg = document.getElementById('report-dialog');
      const tType = document.getElementById('report-target-type');
      const tID = document.getElementById('report-target-id');
      if (!dlg || !tType || !tID) return;
      tType.value = btn.dataset.reportTarget;
      tID.value = btn.dataset.reportId;
      dlg.showModal();
    });

    const reportForm = document.querySelector('form[data-ajax-report]');
    if (reportForm) {
      reportForm.addEventListener('submit', async e => {
        e.preventDefault();
        try {
          const body = new URLSearchParams(new FormData(reportForm));
          const resp = await fetch(reportForm.action, {
            method: 'POST',
            headers: { ...FETCH_HEADERS, 'Content-Type': 'application/x-www-form-urlencoded' },
            body,
          });
          if (!resp.ok) throw new Error();
          document.getElementById('report-dialog')?.close();
          reportForm.reset();
          toast('举报已提交，感谢你维护社区秩序');
        } catch {
          toast('举报提交失败', 'err');
        }
      });
    }
  }

  // ---------- Notifications Popover & Real-Time SSE Stream ----------
  function initNotificationsAndSSE() {
    const authed = document.body.dataset.authenticated === '1';
    const currentUserID = Number(document.body.dataset.userId || 0);
    const bellBtn = document.getElementById('notif-bell-btn');
    const notifList = document.getElementById('notif-list');
    const badge = document.getElementById('notif-badge');
    const readAllBtn = document.getElementById('notif-read-all');

    function setBadge(count) {
      if (!badge) return;
      badge.textContent = String(count);
      badge.classList.toggle('hidden', count <= 0);
    }

    async function loadNotifications() {
      if (!notifList) return;
      notifList.innerHTML = '<p class="muted small-text">加载中…</p>';
      try {
        const resp = await fetch('/api/v1/notifications', { headers: FETCH_HEADERS });
        if (!resp.ok) throw new Error();
        const data = await resp.json();
        setBadge(data.unread || 0);
        if (!data.notifications || data.notifications.length === 0) {
          notifList.innerHTML = '<p class="muted small-text">暂时没有新通知。</p>';
          return;
        }
        notifList.innerHTML = '';
        data.notifications.forEach(n => {
          const row = document.createElement('a');
          row.className = 'notif-item' + (n.is_read ? '' : ' unread');
          row.href = n.post_id ? `/posts/${n.post_id}${n.comment_id ? '#comment-' + n.comment_id : ''}` : '/account#notifications';
          const msg = document.createElement('div');
          msg.textContent = n.message;
          const time = document.createElement('small');
          time.className = 'muted';
          time.textContent = new Date(n.created_at).toLocaleString();
          row.append(msg, time);
          row.addEventListener('click', () => {
            if (!n.is_read) {
              fetch(`/notifications/${n.id}/read`, { method: 'POST', headers: FETCH_HEADERS }).catch(() => {});
            }
          });
          notifList.appendChild(row);
        });
      } catch {
        notifList.innerHTML = '<p class="muted small-text">加载通知失败。</p>';
      }
    }

    if (bellBtn) {
      bellBtn.addEventListener('click', loadNotifications);
    }
    if (readAllBtn) {
      readAllBtn.addEventListener('click', async () => {
        await fetch('/notifications/read-all', { method: 'POST', headers: FETCH_HEADERS });
        setBadge(0);
        loadNotifications();
        toast('已将全部通知标为已读');
      });
    }

    // Always connect SSE for Live Lounge, Danmaku, Presence & Notifications
    const postShell = document.querySelector('[data-post-detail]');
    const postID = postShell ? postShell.dataset.postId : '';
    if (!('EventSource' in window)) return;

    const url = postID ? `/events/stream?post_id=${encodeURIComponent(postID)}` : '/events/stream';
    let es = null;
    let liveReplyCount = 0;

    function connectSSE() {
      if (es && es.readyState !== EventSource.CLOSED) return;
      es = new EventSource(url);

      es.addEventListener('lounge_msg', e => {
        try {
          const msg = JSON.parse(e.data);
          if (msg.data && msg.data.message && typeof window.__agoraOnLoungeMessage === 'function') {
            window.__agoraOnLoungeMessage(msg.data.message, msg.data.online, msg.data.online_users);
          }
        } catch {}
      });

      es.addEventListener('lounge_presence', e => {
        try {
          const msg = JSON.parse(e.data);
          if (msg.data && typeof msg.data.online === 'number' && typeof window.__agoraOnLoungePresence === 'function') {
            window.__agoraOnLoungePresence(msg.data.online, msg.data.online_users);
          }
        } catch {}
      });

      es.addEventListener('notification', e => {
        try {
          const msg = JSON.parse(e.data);
          if (msg.data && typeof msg.data.unread === 'number') {
            setBadge(msg.data.unread);
          }
          if (msg.data && msg.data.message) {
            toast('🔔 ' + msg.data.message);
          }
        } catch {}
      });

      es.addEventListener('new_reply', e => {
        try {
          const msg = JSON.parse(e.data);
          if (msg.data && Number(msg.data.author_id) === currentUserID) return;
          liveReplyCount++;
          const banner = document.getElementById('live-reply-banner');
          const txt = document.getElementById('live-reply-text');
          if (banner && txt) {
            const who = msg.data?.author || '社区成员';
            const kindLabel = msg.data?.root_comment_id
              ? `${who} 发表了楼中楼回复`
              : `${who} 发表了 #${msg.data?.floor_no || '新'}楼`;
            txt.textContent = `⚡ 有 ${liveReplyCount} 条新回复到达（最新：${kindLabel}）`;
            banner.classList.remove('hidden');
          }
        } catch {}
      });

      es.addEventListener('poll_update', e => {
        try {
          const msg = JSON.parse(e.data);
          if (msg.data && msg.data.poll) {
            const box = document.getElementById(`poll-${msg.data.poll.id}`);
            if (box) renderPollState(box, msg.data.poll);
          }
        } catch {}
      });

      es.addEventListener('presence', e => {
        try {
          const msg = JSON.parse(e.data);
          const el = document.getElementById('live-readers-count');
          if (el && msg.data && typeof msg.data.readers === 'number') {
            el.textContent = String(Math.max(0, msg.data.readers));
          }
        } catch {}
      });

      es.addEventListener('annotation', () => {
        if (typeof window.__agoraRefreshMarginalia === 'function') {
          window.__agoraRefreshMarginalia();
        }
      });
    }

    connectSSE();
    // Cleanly close SSE when navigating away so stale sockets never linger, and reconnect on bfcache restore.
    window.addEventListener('pagehide', () => {
      if (es) {
        es.close();
        es = null;
      }
    });
    window.addEventListener('pageshow', e => {
      if (e.persisted || !es || es.readyState === EventSource.CLOSED) {
        connectSSE();
      }
    });

    document.querySelectorAll('[data-reload-page]').forEach(btn => {
      btn.addEventListener('click', () => window.location.reload());
    });
  }

  // ---------- Global Keyboard Shortcuts & Ctrl+K Command Palette ----------
  function initCommandPalette() {
    const dlg = document.getElementById('cmd-palette-dialog');
    const input = document.getElementById('cmd-palette-input');
    const results = document.getElementById('cmd-search-results');
    const quickLinks = document.getElementById('cmd-quick-links');
    if (!dlg || !input) return;

    let timer = null;
    input.addEventListener('input', () => {
      const q = input.value.trim();
      if (!q) {
        results?.classList.add('hidden');
        quickLinks?.classList.remove('hidden');
        return;
      }
      window.clearTimeout(timer);
      timer = window.setTimeout(async () => {
        try {
          const resp = await fetch('/api/v1/search?q=' + encodeURIComponent(q), { headers: FETCH_HEADERS });
          const data = await resp.json();
          if (!results) return;
          results.innerHTML = '';
          const items = (data.results || []).slice(0, 6);
          if (items.length === 0) {
            results.innerHTML = '<div class="muted small-text cmd-empty">没有匹配结果，按回车前往完整搜索页</div>';
          } else {
            items.forEach(r => {
              const a = document.createElement('a');
              a.className = 'cmd-item';
              a.href = `/posts/${r.post.id}`;
              const title = document.createElement('span');
              title.textContent = r.post.title;
              const badge = document.createElement('kbd');
              badge.textContent = r.post.category_name || '主题';
              a.append(title, badge);
              results.appendChild(a);
            });
          }
          quickLinks?.classList.add('hidden');
          results.classList.remove('hidden');
        } catch {}
      }, 180);
    });

    input.addEventListener('keydown', e => {
      if (e.key === 'Enter' && input.value.trim()) {
        const first = results?.querySelector('a.cmd-item');
        if (first) {
          first.click();
        } else {
          window.location.href = '/search?q=' + encodeURIComponent(input.value.trim());
        }
      }
    });
  }

  // ---------- Paragraph Marginalia (Medium / Hypothes.is style) ----------
  function initMarginalia() {
    const host = document.getElementById('post-markdown-body');
    const drawer = document.getElementById('marginalia-drawer');
    if (!host || !drawer) return;
    const postID = host.dataset.marginaliaHost;
    const titleEl = document.getElementById('marginalia-title');
    const quoteEl = document.getElementById('marginalia-quote');
    const listEl = document.getElementById('marginalia-list');
    const form = document.getElementById('marginalia-form');
    const paraInput = document.getElementById('marginalia-para-key');
    const bodyInput = document.getElementById('marginalia-input');
    const closeBtn = document.getElementById('marginalia-close');

    let allAnnotations = [];
    let activePara = '';
    let activeQuote = '';

    function byPara(key) {
      return allAnnotations.filter(a => a.paragraph_key === key);
    }

    function renderDrawer() {
      if (!activePara || !listEl) return;
      const items = byPara(activePara);
      if (titleEl) titleEl.textContent = `✍️ 段落批注 (${activePara} · ${items.length} 条)`;
      if (quoteEl) quoteEl.textContent = activeQuote || '';
      if (paraInput) paraInput.value = activePara;
      listEl.innerHTML = '';
      if (items.length === 0) {
        listEl.innerHTML = '<p class="muted small-text">这一段还没有批注，写下你的第一条边注吧！</p>';
        return;
      }
      items.forEach(a => {
        const card = document.createElement('div');
        card.className = 'marginalia-card';
        const head = document.createElement('div');
        head.className = 'marginalia-card-head';
        const author = document.createElement('a');
        author.href = `/u/${a.author_username}`;
        author.className = 'text-link';
        author.textContent = a.author_display_name;
        const ts = document.createElement('span');
        ts.className = 'muted small-text';
        ts.textContent = new Date(a.created_at).toLocaleString();
        head.append(author, ts);
        const body = document.createElement('p');
        body.textContent = a.body;
        card.append(head, body);
        listEl.appendChild(card);
      });
    }

    function decorateParagraphs() {
      host.querySelectorAll('p[data-para]').forEach(p => {
        const key = p.dataset.para;
        const cnt = byPara(key).length;
        let btn = p.querySelector('.para-note-trigger');
        if (!btn) {
          p.classList.add('annotatable-para');
          btn = document.createElement('button');
          btn.type = 'button';
          btn.className = 'para-note-trigger';
          btn.addEventListener('click', () => {
            activePara = key;
            activeQuote = p.textContent.replace(/💬\s*\d+|\+\s*批注/g, '').trim().slice(0, 140);
            drawer.classList.remove('hidden');
            renderDrawer();
            bodyInput?.focus();
          });
          p.appendChild(btn);
        }
        btn.textContent = cnt > 0 ? `💬 ${cnt}` : '+ 批注';
        btn.classList.toggle('has-notes', cnt > 0);
      });
    }

    async function loadAnnotations() {
      try {
        const resp = await fetch(`/posts/${postID}/annotations`, { headers: FETCH_HEADERS });
        if (!resp.ok) return;
        const data = await resp.json();
        allAnnotations = data.annotations || [];
        decorateParagraphs();
        if (!drawer.classList.contains('hidden')) renderDrawer();
      } catch {}
    }

    closeBtn?.addEventListener('click', () => drawer.classList.add('hidden'));

    form?.addEventListener('submit', async e => {
      e.preventDefault();
      if (!activePara || !bodyInput) return;
      const body = bodyInput.value.trim();
      if (body.length < 2) return;
      try {
        const resp = await fetch(`/posts/${postID}/annotations`, {
          method: 'POST',
          headers: { ...FETCH_HEADERS, 'Content-Type': 'application/json' },
          body: JSON.stringify({
            paragraph_key: activePara,
            quote_text: activeQuote,
            body,
          }),
        });
        if (!resp.ok) throw new Error();
        bodyInput.value = '';
        toast('段落批注已发布 (+4 XP)');
        await loadAnnotations();
      } catch {
        toast('批注发布失败，请检查登录状态', 'err');
      }
    });

    window.__agoraRefreshMarginalia = loadAnnotations;
    loadAnnotations();
  }

  function initPWA() {
    if ('serviceWorker' in navigator && (window.location.protocol === 'https:' || window.location.hostname === '127.0.0.1' || window.location.hostname === 'localhost')) {
      navigator.serviceWorker.register('/sw.js').catch(() => {});
    }
  }

  function initKeyboardShortcuts() {
    let kbIdx = -1;
    window.addEventListener('keydown', e => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        const dlg = document.getElementById('cmd-palette-dialog');
        if (dlg) {
          if (dlg.open) dlg.close();
          else {
            dlg.showModal();
            document.getElementById('cmd-palette-input')?.focus();
          }
        }
        return;
      }
      const tag = document.activeElement?.tagName;
      if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || document.activeElement?.isContentEditable) {
        return;
      }
      if (e.metaKey || e.ctrlKey || e.altKey) return;

      if (e.key === '/') {
        e.preventDefault();
        document.getElementById('site-search-input')?.focus();
      } else if (e.key === 'n') {
        e.preventDefault();
        window.location.href = '/posts/new';
      } else if (e.key === 'r' && typeof window.__agoraOpenComposer === 'function') {
        e.preventDefault();
        window.__agoraOpenComposer();
      } else if (e.key === 't') {
        e.preventDefault();
        toggleTheme();
      } else if (e.key === '?') {
        e.preventDefault();
        const dlg = document.getElementById('shortcuts-dialog');
        if (dlg) {
          if (dlg.open) dlg.close();
          else dlg.showModal();
        }
      } else if (e.key === 'j' || e.key === 'k') {
        const items = Array.from(document.querySelectorAll('[data-kb-item]'));
        if (items.length === 0) return;
        e.preventDefault();
        items.forEach(el => el.classList.remove('kb-active'));
        kbIdx = e.key === 'j' ? Math.min(items.length - 1, kbIdx + 1) : Math.max(0, kbIdx - 1);
        items[kbIdx].classList.add('kb-active');
        items[kbIdx].scrollIntoView({ behavior: 'smooth', block: 'center' });
      } else if (e.key === 'Enter' && kbIdx >= 0) {
        const items = Array.from(document.querySelectorAll('[data-kb-item]'));
        const link = items[kbIdx]?.querySelector('[data-kb-link]');
        if (link) link.click();
      }
    });
  }

  // Boot all modules
  initTheme();
  initDialogs();
  initAjaxLikes();
  initAjaxBookmarks();
  initAjaxReactions();
  initCheckIn();
  initAjaxFollow();
  initAjaxPolls();
  initSubReplies();
  initComposerAndQuotes();
  initEditorEnhancements();
  injectCodeCopyButtons();
  initTimelineAndTOC();
  // ---------- Slide-Over Post Peek Drawer ----------
  function initPeekDrawer() {
    const drawer = document.getElementById('peek-drawer');
    const titleEl = document.getElementById('peek-title');
    const catEl = document.getElementById('peek-category');
    const fullLink = document.getElementById('peek-full-link');
    const bodyEl = document.getElementById('peek-body');
    const closeBtn = document.getElementById('peek-close');
    if (!drawer || !bodyEl) return;

    const close = () => drawer.classList.add('hidden');
    closeBtn?.addEventListener('click', close);
    window.addEventListener('keydown', e => { if (e.key === 'Escape') close(); });

    document.addEventListener('click', async e => {
      const btn = e.target.closest('[data-peek-post]');
      if (!btn) return;
      e.preventDefault();
      const id = btn.dataset.peekPost;
      drawer.classList.remove('hidden');
      if (titleEl) titleEl.textContent = '正在加载…';
      if (fullLink) fullLink.href = `/posts/${id}`;
      bodyEl.innerHTML = '<p class="muted">正在加载讨论…</p>';
      try {
        const resp = await fetch(`/api/v1/posts/${id}`, { headers: FETCH_HEADERS });
        if (!resp.ok) throw new Error();
        const data = await resp.json();
        const p = data.post;
        if (titleEl) titleEl.textContent = p.title;
        if (catEl) catEl.textContent = p.category_name || '主题';
        bodyEl.innerHTML = '';

        const meta = document.createElement('div');
        meta.className = 'peek-meta muted small-text';
        meta.textContent = `${p.author_display_name} (@${p.author_username}) · ${p.like_count} 赞 · ${p.comment_count} 条回复 · 约 ${data.read_minutes || 1} 分钟`;

        const content = document.createElement('div');
        content.className = 'markdown-body peek-markdown';
        content.innerHTML = data.rendered_html || '';

        bodyEl.append(meta, content);
        injectCodeCopyButtons(content);

        if (Array.isArray(data.backlinks) && data.backlinks.length > 0) {
          const blSec = document.createElement('div');
          blSec.className = 'peek-section';
          const h = document.createElement('h4');
          h.textContent = `反向引用 (${data.backlinks.length})`;
          blSec.appendChild(h);
          data.backlinks.forEach(b => {
            const a = document.createElement('a');
            a.className = 'peek-mini-link';
            a.href = `/posts/${b.source_post_id}`;
            a.textContent = `${b.source_title} — ${b.author_display_name}`;
            blSec.appendChild(a);
          });
          bodyEl.appendChild(blSec);
        }

        const comments = Array.isArray(data.comments) ? data.comments.slice(0, 4) : [];
        if (comments.length > 0) {
          const cmSec = document.createElement('div');
          cmSec.className = 'peek-section';
          const h = document.createElement('h4');
          h.textContent = `前 ${comments.length} 条回复`;
          cmSec.appendChild(h);
          comments.forEach(c => {
            const item = document.createElement('div');
            item.className = 'peek-comment';
            const who = document.createElement('strong');
            who.textContent = `#${c.floor_no || 2}楼 ${c.author_display_name}`;
            const txt = document.createElement('p');
            txt.textContent = (c.body || '').replace(/[*_`#>~]/g, '').replace(/\s+/g, ' ').trim().slice(0, 180);
            item.append(who, txt);
            cmSec.appendChild(item);
          });
          bodyEl.appendChild(cmSec);
        }
      } catch {
        bodyEl.innerHTML = '<p class="muted">速览加载失败，请点击右上角「全屏阅读」打开。</p>';
      }
    });
  }

  // ---------- Hover User Profile Popcard ----------
  function initUserHoverCards() {
    const card = document.getElementById('user-hover-card');
    if (!card) return;
    const cache = new Map();
    let showTimer = null;
    let hideTimer = null;

    function renderCard(u) {
      card.innerHTML = '';
      const head = document.createElement('div');
      head.className = 'hover-card-head';
      const title = document.createElement('div');
      const strong = document.createElement('strong');
      strong.textContent = u.display_name;
      const lv = document.createElement('span');
      lv.className = `lv-badge lv-tier-${u.level?.tier || 1}`;
      lv.textContent = `Lv.${u.level?.level || 1} ${u.level?.title || ''}`;
      title.append(strong, ' ', lv);
      const link = document.createElement('a');
      link.href = `/u/${u.username}`;
      link.className = 'btn btn-ghost btn-xs';
      link.textContent = '主页 →';
      head.append(title, link);

      const sub = document.createElement('div');
      sub.className = 'muted small-text';
      sub.textContent = `@${u.username} · ${u.xp} XP · 连续签到 ${u.checkin_streak} 天`;

      const bio = document.createElement('p');
      bio.className = 'small-text hover-card-bio';
      bio.textContent = u.bio || '这位社区成员很神秘，还没有留下简介。';

      const stats = document.createElement('div');
      stats.className = 'hover-card-stats small-text muted';
      stats.textContent = `主题 ${u.post_count} · 回复 ${u.comment_count} · 粉丝 ${u.follower_count}`;

      card.append(head, sub, bio, stats);

      if (Array.isArray(u.badges) && u.badges.length > 0) {
        const wall = document.createElement('div');
        wall.className = 'badge-wall';
        u.badges.slice(0, 4).forEach(b => {
          const chip = document.createElement('span');
          chip.className = `medal-chip medal-${b.tier}`;
          chip.textContent = `${b.icon} ${b.name}`;
          wall.appendChild(chip);
        });
        card.appendChild(wall);
      }
    }

    document.addEventListener('mouseover', e => {
      const target = e.target.closest('[data-user-card]');
      if (!target) return;
      const uname = target.dataset.userCard;
      window.clearTimeout(hideTimer);
      window.clearTimeout(showTimer);
      showTimer = window.setTimeout(async () => {
        try {
          let data = cache.get(uname);
          if (!data) {
            const resp = await fetch(`/api/v1/users/${encodeURIComponent(uname)}/card`, { headers: FETCH_HEADERS });
            if (!resp.ok) return;
            data = await resp.json();
            cache.set(uname, data);
          }
          renderCard(data);
          card.classList.remove('hidden');
        } catch {}
      }, 260);
    });

    document.addEventListener('mouseout', e => {
      const target = e.target.closest('[data-user-card]');
      if (!target) return;
      window.clearTimeout(showTimer);
      hideTimer = window.setTimeout(() => card.classList.add('hidden'), 320);
    });
    card.addEventListener('mouseenter', () => window.clearTimeout(hideTimer));
    card.addEventListener('mouseleave', () => {
      hideTimer = window.setTimeout(() => card.classList.add('hidden'), 200);
    });
  }

  // ---------- Floating Live Lounge + Real-Time Danmaku ----------
  function initLoungeAndDanmaku() {
    const toggleBtn = document.getElementById('lounge-toggle-btn');
    const closeBtn = document.getElementById('lounge-close-btn');
    const panel = document.getElementById('lounge-panel');
    const listEl = document.getElementById('lounge-messages');
    const form = document.getElementById('lounge-form');
    const input = document.getElementById('lounge-input');
    const danmakuChk = document.getElementById('lounge-danmaku-chk');
    const toneSel = document.getElementById('lounge-tone');
    const onlinePill = document.getElementById('lounge-online-pill');
    const onlineText = document.getElementById('lounge-online-text');
    const danmakuStage = document.getElementById('danmaku-stage');
    const danmakuToggleBtn = document.getElementById('danmaku-toggle-btn');

    let loaded = false;
    let laneCursor = 0;
    let cachedMessages = [];
    const seenMsgIDs = new Set();
    let sending = false;
    let danmakuOn = localStorage.getItem('agora:danmaku') === '1';

    function syncDanmakuUI() {
      danmakuStage?.classList.toggle('hidden', !danmakuOn);
      if (danmakuToggleBtn) {
        danmakuToggleBtn.textContent = danmakuOn ? '🌠 弹幕: 开' : '🌠 弹幕: 关';
        danmakuToggleBtn.classList.toggle('btn-primary', danmakuOn);
        danmakuToggleBtn.classList.toggle('btn-ghost', !danmakuOn);
      }
    }

    function fireDanmaku(msg) {
      if (!danmakuOn || !danmakuStage || !msg || !msg.body) return;
      laneCursor = (laneCursor % 5) + 1;
      const pill = document.createElement('div');
      const tone = ['blue', 'emerald', 'amber', 'pink', 'violet'].includes(msg.color_tone) ? msg.color_tone : 'blue';
      pill.className = `danmaku-item danmaku-lane-${laneCursor} danmaku-tone-${tone}`;
      pill.textContent = `${msg.author_display_name || '成员'}：${msg.body}`;
      pill.addEventListener('animationend', () => pill.remove());
      danmakuStage.appendChild(pill);
    }

    function appendMessage(msg) {
      if (!listEl || !msg) return;
      if (msg.id) {
        if (seenMsgIDs.has(msg.id)) return;
        seenMsgIDs.add(msg.id);
      }
      const emptyPlaceholder = listEl.querySelector('p.muted');
      if (emptyPlaceholder) emptyPlaceholder.remove();
      const row = document.createElement('div');
      row.className = `lounge-msg tone-${msg.color_tone || 'blue'}`;
      const who = document.createElement('strong');
      who.textContent = msg.author_display_name || msg.author_username || '成员';
      const body = document.createElement('span');
      body.textContent = '：' + msg.body;
      row.append(who, body);
      listEl.appendChild(row);
      listEl.scrollTop = listEl.scrollHeight;
    }

    function updateOnlineCount(count, onlineUsers) {
      if (typeof count !== 'number' || Number.isNaN(count)) return;
      const val = String(Math.max(0, count));
      if (onlinePill) onlinePill.textContent = val;
      if (onlineText) onlineText.textContent = val;
      const homeOnline = document.getElementById('home-online-count');
      if (homeOnline) homeOnline.textContent = val;
      if (Array.isArray(onlineUsers)) {
        const names = onlineUsers.map(u => u.display_name || u.username).filter(Boolean);
        const summary = names.length > 0
          ? `当前在线：${names.slice(0, 6).join('、')}${names.length > 6 ? ` 等 ${names.length} 人` : ''}`
          : '暂时没有成员在线。';
        const homeNames = document.getElementById('home-online-names');
        if (homeNames) homeNames.textContent = summary;
        if (onlineText && names.length > 0) {
          onlineText.parentElement?.setAttribute('title', summary);
        }
      }
    }

    async function loadLounge() {
      if (loaded) return;
      loaded = true;
      try {
        const resp = await fetch('/api/v1/lounge', { headers: FETCH_HEADERS });
        if (!resp.ok) return;
        const data = await resp.json();
        cachedMessages = data.messages || [];
        updateOnlineCount(typeof data.online === 'number' ? data.online : 0, data.online_users);
        seenMsgIDs.clear();
        if (listEl) {
          listEl.innerHTML = '';
          if (cachedMessages.length === 0) {
            listEl.innerHTML = '<p class="muted small-text">广场安静极了，发第一条实时消息或弹幕吧！</p>';
          } else {
            cachedMessages.forEach(appendMessage);
          }
        }
      } catch {}
    }

    function toggleLounge() {
      if (!panel) return;
      const opening = panel.classList.contains('hidden');
      panel.classList.toggle('hidden');
      toggleBtn?.setAttribute('aria-expanded', opening ? 'true' : 'false');
      if (opening) {
        loadLounge();
        input?.focus();
      }
    }

    async function toggleDanmaku() {
      danmakuOn = !danmakuOn;
      localStorage.setItem('agora:danmaku', danmakuOn ? '1' : '0');
      syncDanmakuUI();
      toast(danmakuOn ? '🌠 实时飘屏弹幕已开启' : '已关闭飘屏弹幕');
      if (danmakuOn) {
        await loadLounge();
        cachedMessages.filter(m => m.is_danmaku).slice(-4).forEach((m, idx) => {
          window.setTimeout(() => fireDanmaku(m), idx * 750);
        });
      }
    }

    toggleBtn?.addEventListener('click', toggleLounge);
    closeBtn?.addEventListener('click', toggleLounge);
    danmakuToggleBtn?.addEventListener('click', toggleDanmaku);
    document.querySelectorAll('[data-toggle-lounge]').forEach(b => b.addEventListener('click', toggleLounge));
    document.querySelectorAll('[data-toggle-danmaku]').forEach(b => b.addEventListener('click', toggleDanmaku));

    form?.addEventListener('submit', async e => {
      e.preventDefault();
      if (sending) return;
      const text = input?.value.trim();
      if (!text) return;
      const submitBtn = form.querySelector('button[type="submit"]');
      sending = true;
      if (submitBtn) submitBtn.disabled = true;
      try {
        const resp = await fetch('/api/v1/lounge', {
          method: 'POST',
          headers: { ...FETCH_HEADERS, 'Content-Type': 'application/json' },
          body: JSON.stringify({
            body: text,
            is_danmaku: Boolean(danmakuChk?.checked),
            color_tone: toneSel?.value || 'blue',
          }),
        });
        const data = await resp.json().catch(() => ({}));
        if (resp.status === 429) {
          toast(data.error || '发言有点快，请稍候再试', 'warn');
          return;
        }
        if (!resp.ok) {
          toast(data.error || (resp.status === 401 ? '请先登录后再发言' : '发送失败，请重试'), 'err');
          return;
        }
        input.value = '';
      } catch {
        toast('网络异常，发送失败', 'err');
      } finally {
        sending = false;
        if (submitBtn) submitBtn.disabled = false;
      }
    });

    window.__agoraOnLoungePresence = (online, onlineUsers) => {
      updateOnlineCount(online, onlineUsers);
    };

    window.__agoraOnLoungeMessage = (msg, online, onlineUsers) => {
      if (typeof online === 'number') updateOnlineCount(online, onlineUsers);
      if (!msg) return;
      if (msg.id && seenMsgIDs.has(msg.id)) return;
      cachedMessages.push(msg);
      if (loaded) {
        appendMessage(msg);
      } else if (msg.id) {
        seenMsgIDs.add(msg.id);
      }
      if (msg.is_danmaku) fireDanmaku(msg);
    };

    syncDanmakuUI();
    if (danmakuOn) loadLounge();
  }

  // ---------- Feed Layout Switcher (List / Bento Grid / Compact) ----------
  function initLayoutSwitcher() {
    const list = document.getElementById('feed-discussion-list');
    const switcher = document.querySelector('[data-layout-switcher]');
    if (!list || !switcher) return;

    function apply(mode) {
      list.classList.remove('feed-mode-list', 'feed-mode-grid', 'feed-mode-compact');
      list.classList.add(`feed-mode-${mode}`);
      switcher.querySelectorAll('[data-feed-layout]').forEach(b => {
        const selected = b.dataset.feedLayout === mode;
        b.classList.toggle('active', selected);
        b.setAttribute('aria-pressed', String(selected));
      });
    }

    const saved = localStorage.getItem('agora:feed_layout') || 'list';
    apply(['list', 'grid', 'compact'].includes(saved) ? saved : 'list');

    switcher.addEventListener('click', e => {
      const btn = e.target.closest('[data-feed-layout]');
      if (!btn) return;
      const mode = btn.dataset.feedLayout;
      localStorage.setItem('agora:feed_layout', mode);
      apply(mode);
    });
  }

  // ---------- Prediction Bets & Time Capsule Witnesses ----------
  function initGameplayActions() {
    document.addEventListener('submit', async e => {
      const betForm = e.target.closest('form[data-ajax-bet]');
      if (betForm) {
        e.preventDefault();
        const submitter = e.submitter;
        const side = submitter?.value || 'yes';
        const amount = Number(betForm.querySelector('select[name="amount_xp"]')?.value || 30);
        try {
          const resp = await fetch(betForm.action, {
            method: 'POST',
            headers: { ...FETCH_HEADERS, 'Content-Type': 'application/json' },
            body: JSON.stringify({ side, amount_xp: amount }),
          });
          const data = await resp.json();
          if (!resp.ok) {
            toast(data.error || '押注失败', 'err');
            return;
          }
          const card = betForm.closest('[data-pred-card]');
          const p = data.prediction;
          if (card && p) {
            card.querySelector('[data-pred-pool]').textContent = String(p.total_pool);
            card.querySelector('[data-pred-bets]').textContent = String(p.bet_count);
            card.querySelector('[data-pred-yes-pct]').textContent = `${p.yes_percent}%`;
            card.querySelector('[data-pred-no-pct]').textContent = `${p.no_percent}%`;
            const meter = card.querySelector('[data-pred-meter]');
            if (meter) meter.value = p.yes_percent;
          }
          toast(`🔮 押注成功！已向 ${side.toUpperCase()} 投入 ${amount} XP`);
        } catch {
          toast('押注请求失败', 'err');
        }
        return;
      }

      const wForm = e.target.closest('form[data-ajax-witness]');
      if (wForm) {
        e.preventDefault();
        const btn = wForm.querySelector('button[type="submit"]');
        try {
          const resp = await fetch(wForm.action, { method: 'POST', headers: FETCH_HEADERS });
          if (!resp.ok) throw new Error();
          const data = await resp.json();
          btn?.classList.toggle('active', Boolean(data.witnessed));
          const lbl = btn?.querySelector('[data-witness-label]');
          const cnt = btn?.querySelector('[data-witness-count]');
          if (lbl) lbl.textContent = data.witnessed ? '已见证' : '围观见证';
          if (cnt) cnt.textContent = String(data.witness_count);
          toast(data.witnessed ? '👁 已加入时光胶囊见证名单' : '已取消见证');
        } catch {
          toast('见证操作失败', 'err');
        }
      }
    });
  }

  function initNavDropdowns() {
    const menus = document.querySelectorAll('details.nav-more, details.mobile-categories');
    if (!menus.length) return;
    document.addEventListener('click', e => {
      menus.forEach(m => {
        if (m.open && !m.contains(e.target)) m.open = false;
      });
    });
    document.addEventListener('keydown', e => {
      if (e.key === 'Escape') menus.forEach(m => { m.open = false; });
    });
  }

  function initEmailVerificationCodes() {
    document.querySelectorAll('[data-send-email-code]').forEach(btn => {
      btn.addEventListener('click', async () => {
        if (btn.disabled) return;
        const purpose = btn.dataset.sendEmailCode;
        const emailInput = document.getElementById(btn.dataset.emailInput || '');
        const hintEl = document.getElementById(btn.dataset.codeHint || '');
        const email = emailInput ? emailInput.value.trim() : '';
        if (!email) {
          toast('请先填写邮箱地址', 'err');
          emailInput?.focus();
          return;
        }
        const origLabel = btn.textContent;
        btn.disabled = true;
        btn.textContent = '发送中…';
        try {
          const resp = await fetch('/api/v1/auth/email-code', {
            method: 'POST',
            headers: { ...FETCH_HEADERS, 'Content-Type': 'application/json' },
            body: JSON.stringify({ email, purpose }),
          });
          const data = await resp.json().catch(() => ({}));
          if (!resp.ok) {
            toast(data.error || '发送验证码失败', 'err');
            if (hintEl && data.error) hintEl.textContent = data.error;
            if (data.cooldown_seconds > 0) {
              startCountdown(btn, origLabel, data.cooldown_seconds);
            } else {
              btn.disabled = false;
              btn.textContent = origLabel;
            }
            return;
          }
          const msg = data.message || '验证码已发送，10 分钟内有效';
          toast(msg);
          if (hintEl) hintEl.textContent = msg;
          startCountdown(btn, origLabel, data.cooldown_seconds || 60);
        } catch {
          toast('网络异常，发送验证码失败', 'err');
          btn.disabled = false;
          btn.textContent = origLabel;
        }
      });
    });

    function startCountdown(btn, origLabel, seconds) {
      let left = Number(seconds) || 60;
      btn.disabled = true;
      btn.textContent = `${left}s 后重发`;
      const timer = window.setInterval(() => {
        left -= 1;
        if (left <= 0) {
          window.clearInterval(timer);
          btn.disabled = false;
          btn.textContent = origLabel;
        } else {
          btn.textContent = `${left}s 后重发`;
        }
      }, 1000);
    }
  }

  // ---------- AJAX Comment & Sub-Reply Submission (Anti-Double-Submit + Draft Preservation) ----------
  function initAjaxComments() {
    document.addEventListener('submit', async e => {
      const form = e.target.closest('form[data-ajax-comment]');
      if (!form) return;
      e.preventDefault();
      if (form.dataset.submitting === '1') return;
      const submitBtn = form.querySelector('button[type="submit"]');
      const origLabel = submitBtn ? submitBtn.textContent : '';
      form.dataset.submitting = '1';
      if (submitBtn) {
        submitBtn.disabled = true;
        submitBtn.textContent = '发送中…';
      }
      try {
        const body = new URLSearchParams(new FormData(form));
        const resp = await fetch(form.action, {
          method: 'POST',
          headers: { ...FETCH_HEADERS, 'Content-Type': 'application/x-www-form-urlencoded' },
          body,
        });
        const data = await resp.json().catch(() => ({}));
        if (resp.status === 429) {
          toast(data.error || '回复有点频繁，请稍候再试', 'warn');
          return;
        }
        if (!resp.ok) {
          toast(data.error || (resp.status === 401 ? '请先登录后再回复' : '发表回复失败，请检查内容后重试'), 'err');
          return;
        }
        if (form.dataset.draftKey) {
          try { localStorage.removeItem('agora:draft:' + form.dataset.draftKey); } catch {}
        }
        toast('回复已发布');
        const targetURL = data.redirect_url || window.location.pathname + (data.id ? `#comment-${data.id}` : '#comments');
        if (window.location.pathname === targetURL.split('#')[0]) {
          window.location.hash = targetURL.includes('#') ? targetURL.slice(targetURL.indexOf('#')) : '#comments';
          window.location.reload();
        } else {
          window.location.href = targetURL;
        }
      } catch {
        toast('网络异常，回复内容已为您保留，请重试', 'err');
      } finally {
        delete form.dataset.submitting;
        if (submitBtn) {
          submitBtn.disabled = false;
          submitBtn.textContent = origLabel;
        }
      }
    });
  }

  initAjaxComments();
  initNavDropdowns();
  initEmailVerificationCodes();
  initModals();
  initCommandPalette();
  initMarginalia();
  initPeekDrawer();
  initUserHoverCards();
  initLoungeAndDanmaku();
  initLayoutSwitcher();
  initGameplayActions();
  initPWA();
  initNotificationsAndSSE();
  initKeyboardShortcuts();
})();
