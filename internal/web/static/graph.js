(() => {
  'use strict';

  const canvas = document.getElementById('knowledge-graph-canvas');
  if (!canvas) return;
  const ctx = canvas.getContext('2d');
  const inspector = document.getElementById('graph-inspector');
  const inspKind = document.getElementById('inspector-kind');
  const inspTitle = document.getElementById('inspector-title');
  const inspMeta = document.getElementById('inspector-meta');
  const inspLink = document.getElementById('inspector-link');
  const searchInput = document.getElementById('graph-search');
  const resetBtn = document.getElementById('graph-reset-btn');

  const COLORS = {
    article: '#0ea5e9',
    debate: '#ec4899',
    question: '#f59e0b',
    discussion: '#3457d5',
    tag: '#8b5cf6',
  };
  const LABELS = {
    article: '📖 专栏文章',
    debate: '⚖️ 正反辩论',
    question: '❓ 技术问答',
    discussion: '💬 社区讨论',
    tag: '# 社区标签',
  };

  let nodes = [];
  let edges = [];
  let activeKind = 'all';
  let searchQuery = '';
  let hovered = null;
  let selected = null;
  let dragging = null;
  let panX = 0;
  let panY = 0;
  let zoom = 1;
  let isPanning = false;
  let panStartX = 0;
  let panStartY = 0;

  function resizeCanvas() {
    const rect = canvas.getBoundingClientRect();
    const dpr = Math.min(window.devicePixelRatio || 1, 2);
    canvas.width = Math.max(320, Math.floor(rect.width * dpr));
    canvas.height = Math.max(420, Math.floor(rect.height * dpr));
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
  }

  function screenToWorld(clientX, clientY) {
    const rect = canvas.getBoundingClientRect();
    const sx = clientX - rect.left;
    const sy = clientY - rect.top;
    return {
      x: (sx - rect.width / 2 - panX) / zoom,
      y: (sy - rect.height / 2 - panY) / zoom,
    };
  }

  function isVisible(n) {
    if (activeKind !== 'all' && n.kind !== activeKind) return false;
    if (searchQuery && !n.label.toLowerCase().includes(searchQuery)) return false;
    return true;
  }

  function stepPhysics() {
    const kRepel = 5200;
    const kSpring = 0.014;
    const damping = 0.85;
    const centerPull = 0.006;

    for (let i = 0; i < nodes.length; i++) {
      const a = nodes[i];
      if (!isVisible(a)) continue;
      a.vx += -a.x * centerPull;
      a.vy += -a.y * centerPull;
      for (let j = i + 1; j < nodes.length; j++) {
        const b = nodes[j];
        if (!isVisible(b)) continue;
        let dx = b.x - a.x;
        let dy = b.y - a.y;
        let dist2 = dx * dx + dy * dy + 25;
        let f = kRepel / dist2;
        let dist = Math.sqrt(dist2);
        let fx = (dx / dist) * f;
        let fy = (dy / dist) * f;
        a.vx -= fx;
        a.vy -= fy;
        b.vx += fx;
        b.vy += fy;
      }
    }

    for (const e of edges) {
      const s = e.sourceNode;
      const t = e.targetNode;
      if (!s || !t || !isVisible(s) || !isVisible(t)) continue;
      const ideal = e.kind === 'wikilink' ? 110 : e.kind === 'series' ? 95 : 135;
      const dx = t.x - s.x;
      const dy = t.y - s.y;
      const dist = Math.sqrt(dx * dx + dy * dy) || 1;
      const delta = (dist - ideal) * kSpring;
      const fx = (dx / dist) * delta;
      const fy = (dy / dist) * delta;
      s.vx += fx;
      s.vy += fy;
      t.vx -= fx;
      t.vy -= fy;
    }

    for (const n of nodes) {
      if (n === dragging) continue;
      n.vx *= damping;
      n.vy *= damping;
      n.x += Math.max(-14, Math.min(14, n.vx));
      n.y += Math.max(-14, Math.min(14, n.vy));
    }
  }

  function draw() {
    const rect = canvas.getBoundingClientRect();
    const w = rect.width;
    const h = rect.height;
    const dark = document.documentElement.dataset.theme === 'dark';

    ctx.clearRect(0, 0, w, h);
    ctx.save();
    ctx.translate(w / 2 + panX, h / 2 + panY);
    ctx.scale(zoom, zoom);

    // Draw edges
    for (const e of edges) {
      const s = e.sourceNode;
      const t = e.targetNode;
      if (!s || !t || !isVisible(s) || !isVisible(t)) continue;
      const highlight = hovered && (s === hovered || t === hovered);
      ctx.beginPath();
      ctx.moveTo(s.x, s.y);
      ctx.lineTo(t.x, t.y);
      if (e.kind === 'wikilink') {
        ctx.strokeStyle = highlight ? '#06b6d4' : 'rgba(6, 182, 212, 0.72)';
        ctx.lineWidth = highlight ? 3 : 2;
      } else if (e.kind === 'series') {
        ctx.strokeStyle = highlight ? '#f59e0b' : 'rgba(245, 158, 11, 0.65)';
        ctx.lineWidth = 2;
      } else {
        ctx.strokeStyle = highlight
          ? 'rgba(139, 92, 246, 0.75)'
          : dark ? 'rgba(148, 163, 184, 0.22)' : 'rgba(100, 116, 139, 0.22)';
        ctx.lineWidth = 1;
      }
      ctx.stroke();
    }

    // Draw nodes
    for (const n of nodes) {
      if (!isVisible(n)) continue;
      const r = n.radius;
      const isHot = n === hovered || n === selected;
      ctx.beginPath();
      ctx.arc(n.x, n.y, isHot ? r + 3 : r, 0, Math.PI * 2);
      ctx.fillStyle = COLORS[n.kind] || '#3457d5';
      ctx.fill();
      ctx.lineWidth = isHot ? 3 : 1.5;
      ctx.strokeStyle = dark ? '#0b1120' : '#ffffff';
      ctx.stroke();

      // Label
      const label = n.label.length > 18 ? n.label.slice(0, 18) + '…' : n.label;
      ctx.font = isHot ? '600 12px sans-serif' : '500 11px sans-serif';
      ctx.textAlign = 'center';
      ctx.fillStyle = dark ? '#e2e8f0' : '#0f172a';
      ctx.fillText(label, n.x, n.y + r + 14);
    }

    ctx.restore();
  }

  function findNodeAt(wx, wy) {
    for (let i = nodes.length - 1; i >= 0; i--) {
      const n = nodes[i];
      if (!isVisible(n)) continue;
      const dx = wx - n.x;
      const dy = wy - n.y;
      if (dx * dx + dy * dy <= (n.radius + 6) * (n.radius + 6)) return n;
    }
    return null;
  }

  function showInspector(n) {
    selected = n;
    if (!n || !inspector) {
      inspector?.classList.add('hidden');
      return;
    }
    inspKind.textContent = LABELS[n.kind] || n.kind;
    inspTitle.textContent = n.label;
    inspMeta.textContent = n.category_name
      ? `版块：${n.category_name} · 连接权重 ${n.weight}`
      : `关联内容数：${n.weight}`;
    inspLink.href = n.url || '/';
    inspector.classList.remove('hidden');
  }

  function loop() {
    stepPhysics();
    draw();
    window.requestAnimationFrame(loop);
  }

  async function boot() {
    resizeCanvas();
    window.addEventListener('resize', resizeCanvas);
    try {
      const resp = await fetch('/api/v1/graph?limit=80', {
        headers: { 'X-Requested-With': 'fetch', 'Accept': 'application/json' },
      });
      const data = await resp.json();
      const map = new Map();
      nodes = (data.nodes || []).map((n, i) => {
        const angle = (i / Math.max(1, (data.nodes || []).length)) * Math.PI * 2;
        const dist = n.kind === 'tag' ? 190 : 95 + (i % 5) * 28;
        const obj = {
          ...n,
          x: Math.cos(angle) * dist,
          y: Math.sin(angle) * dist,
          vx: 0,
          vy: 0,
          radius: n.kind === 'tag' ? Math.min(14, 7 + n.weight * 1.4) : Math.min(20, 10 + Math.sqrt(n.weight || 1) * 2.2),
        };
        map.set(obj.id, obj);
        return obj;
      });
      edges = (data.edges || []).map(e => ({
        ...e,
        sourceNode: map.get(e.source),
        targetNode: map.get(e.target),
      })).filter(e => e.sourceNode && e.targetNode);

      loop();
    } catch {
      if (inspector) {
        inspTitle.textContent = '加载图谱数据失败';
        inspector.classList.remove('hidden');
      }
    }
  }

  canvas.addEventListener('pointerdown', e => {
    const pos = screenToWorld(e.clientX, e.clientY);
    const hit = findNodeAt(pos.x, pos.y);
    if (hit) {
      dragging = hit;
      showInspector(hit);
    } else {
      isPanning = true;
      panStartX = e.clientX - panX;
      panStartY = e.clientY - panY;
    }
  });

  window.addEventListener('pointermove', e => {
    const pos = screenToWorld(e.clientX, e.clientY);
    if (dragging) {
      dragging.x = pos.x;
      dragging.y = pos.y;
      dragging.vx = 0;
      dragging.vy = 0;
      return;
    }
    if (isPanning) {
      panX = e.clientX - panStartX;
      panY = e.clientY - panStartY;
      return;
    }
    hovered = findNodeAt(pos.x, pos.y);
    canvas.classList.toggle('cursor-grab', Boolean(hovered));
  });

  window.addEventListener('pointerup', () => {
    dragging = null;
    isPanning = false;
  });

  canvas.addEventListener('dblclick', e => {
    const pos = screenToWorld(e.clientX, e.clientY);
    const hit = findNodeAt(pos.x, pos.y);
    if (hit && hit.url) window.location.href = hit.url;
  });

  canvas.addEventListener('wheel', e => {
    e.preventDefault();
    const factor = e.deltaY < 0 ? 1.1 : 0.9;
    zoom = Math.max(0.45, Math.min(2.6, zoom * factor));
  }, { passive: false });

  document.querySelectorAll('[data-graph-kind]').forEach(btn => {
    btn.addEventListener('click', () => {
      activeKind = btn.dataset.graphKind;
      document.querySelectorAll('[data-graph-kind]').forEach(b => b.classList.toggle('active', b === btn));
    });
  });

  searchInput?.addEventListener('input', () => {
    searchQuery = searchInput.value.trim().toLowerCase();
  });

  resetBtn?.addEventListener('click', () => {
    panX = 0;
    panY = 0;
    zoom = 1;
    activeKind = 'all';
    searchQuery = '';
    if (searchInput) searchInput.value = '';
    document.querySelectorAll('[data-graph-kind]').forEach(b => b.classList.toggle('active', b.dataset.graphKind === 'all'));
  });

  boot();
})();
