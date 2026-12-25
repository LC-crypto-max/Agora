#!/usr/bin/env python3
"""Generate Agora 1080p Promo Video (MP4) & README Preview GIF from live screenshots."""

import os
import subprocess
import tempfile
from pathlib import Path
from PIL import Image, ImageDraw, ImageFilter, ImageFont

WORK_DIR = Path(os.environ.get("AGORA_WORK_DIR", "/work"))
MEDIA_DIR = WORK_DIR / "docs" / "media"
PROMO_DIR = WORK_DIR / "docs" / "promo"
TMP_DIR = Path(tempfile.gettempdir()) / "agora_promo_frames"
FONT_DIR = Path(os.environ.get("AGORA_FONT_DIR", "/fonts"))

W, H = 1920, 1080


def load_font(size: int, bold: bool = False) -> ImageFont.FreeTypeFont:
    candidates = (
        ["msyhbd.ttc", "msyh.ttc", "simhei.ttf", "DejaVuSans-Bold.ttf"]
        if bold
        else ["msyh.ttc", "msyhbd.ttc", "simhei.ttf", "DejaVuSans.ttf"]
    )
    for name in candidates:
        for base in [FONT_DIR, Path("/usr/share/fonts"), Path("/usr/share/fonts/ttf-dejavu")]:
            p = base / name
            if p.exists():
                return ImageFont.truetype(str(p), size)
    return ImageFont.load_default()


def draw_gradient_bg(top_rgb, bottom_rgb, accent_a=None, accent_b=None) -> Image.Image:
    base = Image.new("RGB", (W, H), top_rgb)
    draw = ImageDraw.Draw(base)
    for y in range(H):
        t = y / float(H - 1)
        r = int(top_rgb[0] + (bottom_rgb[0] - top_rgb[0]) * t)
        g = int(top_rgb[1] + (bottom_rgb[1] - top_rgb[1]) * t)
        b = int(top_rgb[2] + (bottom_rgb[2] - top_rgb[2]) * t)
        draw.line([(0, y), (W, y)], fill=(r, g, b))

    rgba = base.convert("RGBA")
    if accent_a:
        glow = Image.new("RGBA", (W, H), (0, 0, 0, 0))
        gd = ImageDraw.Draw(glow)
        gd.ellipse((-220, -180, 920, 740), fill=(*accent_a, 78))
        glow = glow.filter(ImageFilter.GaussianBlur(130))
        rgba = Image.alpha_composite(rgba, glow)
    if accent_b:
        glow2 = Image.new("RGBA", (W, H), (0, 0, 0, 0))
        gd2 = ImageDraw.Draw(glow2)
        gd2.ellipse((1100, 380, 2180, 1260), fill=(*accent_b, 65))
        glow2 = glow2.filter(ImageFilter.GaussianBlur(140))
        rgba = Image.alpha_composite(rgba, glow2)
    return rgba


def draw_badge(draw, x, y, text, size, height, padding, radius, opacity=255):
    font = load_font(size, bold=True)
    left, top, right, bottom = draw.textbbox((0, 0), text, font=font)
    width = right - left + 2 * padding
    draw.rounded_rectangle((x, y, x + width, y + height), radius=radius,
                           fill=(36, 70, 200, opacity))
    # Center the visible glyphs, including fonts with nonzero bearings.
    origin = (x + padding - left, y + (height - (bottom - top)) // 2 - top)
    draw.text(origin, text, font=font, fill=(255, 255, 255, 255))
    return x + width


def make_intro_slide() -> Path:
    img = draw_gradient_bg((13, 18, 32), (23, 35, 68), accent_a=(36, 70, 200), accent_b=(217, 119, 6))
    draw = ImageDraw.Draw(img)

    # Logo pill
    draw_badge(draw, 140, 150, "AGORA v1.0", size=30, height=64, padding=32, radius=32, opacity=230)

    # Main headline
    f_hero = load_font(86, bold=True)
    f_sub = load_font(42, bold=False)
    f_chip = load_font(28, bold=True)

    draw.text((140, 275), "用 Go 和 PostgreSQL 搭建自己的论坛", font=f_hero, fill=(248, 250, 252, 255))
    draw.text((140, 405), "楼中楼讨论 · Markdown 专栏 · 双链知识图谱 · 正反辩论", font=f_sub, fill=(191, 219, 254, 255))
    draw.text((140, 480), "下载服务端程序，或使用 Docker Compose 启动", font=load_font(34), fill=(203, 213, 225, 235))

    # Feature chips
    chips = [
        "中英文全文搜索",
        "可选 Redis 缓存",
        "Obsidian 导出",
        "段落批注",
        "GitHub / QQ / 微信登录",
    ]
    x, y = 140, 610
    chip_layer = Image.new("RGBA", (W, H), (0, 0, 0, 0))
    cd = ImageDraw.Draw(chip_layer)
    for text in chips:
        bbox = cd.textbbox((0, 0), text, font=f_chip)
        tw = bbox[2] - bbox[0]
        pw = tw + 48
        if x + pw > W - 140:
            x = 140
            y += 78
        cd.rounded_rectangle((x, y, x + pw, y + 60), radius=30, fill=(32, 49, 89, 235), outline=(125, 162, 255, 165), width=2)
        cd.text((x + 24, y + 12), text, font=f_chip, fill=(241, 245, 249, 255))
        x += pw + 20
    img = Image.alpha_composite(img, chip_layer)
    draw = ImageDraw.Draw(img)

    # Bottom bar
    draw.text((140, 940), "MIT Open Source · Web / Mobile PWA / Windows Native Desktop", font=load_font(26), fill=(148, 163, 184, 230))

    out = TMP_DIR / "slide_00_intro.png"
    img.convert("RGB").save(out, "PNG")
    return out


def make_feature_slide(idx: int, shot_name: str, badge: str, title: str, subtitle: str, dark_bg: bool = False) -> Path:
    if dark_bg:
        canvas = draw_gradient_bg((12, 15, 24), (20, 28, 48), accent_a=(59, 130, 246), accent_b=(139, 92, 246))
    else:
        canvas = draw_gradient_bg((244, 242, 236), (232, 236, 246), accent_a=(36, 70, 200), accent_b=(245, 158, 11))

    shot = Image.open(MEDIA_DIR / shot_name).convert("RGBA")
    # Fit screenshot cleanly inside a macOS-style browser card
    box_w, box_h = 1520, 810
    shot_resized = shot.resize((box_w, int(box_w * shot.height / shot.width)), Image.Resampling.LANCZOS)
    if shot_resized.height > box_h:
        shot_resized = shot_resized.crop((0, 0, box_w, box_h))

    card_x = (W - box_w) // 2
    card_y = 54
    bar_h = 38
    total_h = bar_h + shot_resized.height

    # Drop shadow
    shadow = Image.new("RGBA", (W, H), (0, 0, 0, 0))
    sd = ImageDraw.Draw(shadow)
    sd.rounded_rectangle((card_x + 8, card_y + 18, card_x + box_w + 8, card_y + total_h + 18), radius=20, fill=(15, 23, 42, 85))
    shadow = shadow.filter(ImageFilter.GaussianBlur(24))
    canvas = Image.alpha_composite(canvas, shadow)

    # Browser chrome card
    chrome_bg = (24, 30, 44, 255) if dark_bg else (255, 255, 255, 255)
    frame = Image.new("RGBA", (box_w, total_h), (0, 0, 0, 0))
    fd = ImageDraw.Draw(frame)
    fd.rounded_rectangle((0, 0, box_w, total_h), radius=18, fill=chrome_bg)
    # Traffic lights
    for i, col in enumerate([(239, 68, 68, 255), (245, 158, 11, 255), (34, 197, 94, 255)]):
        cx = 22 + i * 22
        fd.ellipse((cx, 13, cx + 12, 25), fill=col)
    fd.text((100, 9), "agora.community — Go + PostgreSQL + Redis", font=load_font(17), fill=(148, 163, 184, 230))
    frame.paste(shot_resized, (0, bar_h))

    # Rounded mask for frame
    mask = Image.new("L", (box_w, total_h), 0)
    ImageDraw.Draw(mask).rounded_rectangle((0, 0, box_w, total_h), radius=18, fill=255)
    canvas.paste(frame, (card_x, card_y), mask)

    # Lower-third glass banner
    bar_y = 908
    overlay = Image.new("RGBA", (W, H), (0, 0, 0, 0))
    od = ImageDraw.Draw(overlay)
    panel_fill = (15, 23, 42, 228) if not dark_bg else (30, 41, 59, 235)
    od.rounded_rectangle((120, bar_y, W - 120, bar_y + 126), radius=22, fill=panel_fill, outline=(255, 255, 255, 45), width=2)
    # Badge pill inside banner
    title_x = draw_badge(od, 152, bar_y + 22, badge, size=24, height=40, padding=16, radius=14) + 24
    od.text((title_x, bar_y + 18), title, font=load_font(36, bold=True), fill=(255, 255, 255, 255))
    od.text((title_x, bar_y + 72), subtitle, font=load_font(24), fill=(203, 213, 225, 245))
    canvas = Image.alpha_composite(canvas, overlay)

    out = TMP_DIR / f"slide_{idx:02d}.png"
    canvas.convert("RGB").save(out, "PNG")
    return out


def make_outro_slide() -> Path:
    img = draw_gradient_bg((15, 23, 42), (30, 41, 82), accent_a=(36, 70, 200), accent_b=(16, 185, 129))
    draw = ImageDraw.Draw(img)

    draw.text((160, 180), "30 秒，在你的服务器启动 Agora", font=load_font(76, bold=True), fill=(248, 250, 252, 255))
    draw.text((160, 290), "自带 PostgreSQL + 128MB Redis 缓存加速 · 支持 Windows / macOS / Linux", font=load_font(34), fill=(191, 219, 254, 245))

    # Terminal box
    draw.rounded_rectangle((160, 395, W - 160, 675), radius=22, fill=(9, 13, 22, 235), outline=(71, 85, 105, 180), width=2)
    f_mono = load_font(32, bold=True)
    draw.text((210, 445), "$ git clone https://github.com/LC-crypto-max/Agora.git", font=f_mono, fill=(148, 163, 184, 255))
    draw.text((210, 515), "$ cd Agora && bash scripts/try-agora.sh", font=f_mono, fill=(74, 222, 128, 255))
    draw.text((210, 585), "# Windows: .\\scripts\\try-agora.ps1   |   Docker: docker compose up -d --build", font=load_font(26), fill=(125, 211, 252, 235))

    # CTA Pill
    draw_badge(draw, 160, 755, "Star on GitHub · LC-crypto-max/Agora",
               size=34, height=90, padding=45, radius=45)
    draw.text((160, 920), "Agora · 轻量、快、能沉淀知识图谱的开源社区引擎 · MIT License", font=load_font(26), fill=(148, 163, 184, 230))

    out = TMP_DIR / "slide_07_outro.png"
    img.convert("RGB").save(out, "PNG")
    return out


def run(cmd):
    print(">>", " ".join(cmd), flush=True)
    subprocess.run(cmd, check=True)


def main():
    TMP_DIR.mkdir(parents=True, exist_ok=True)
    PROMO_DIR.mkdir(parents=True, exist_ok=True)

    slides = [
        (make_intro_slide(), 4.2),
        (make_feature_slide(1, "01-home-light.png", "01 首页", "按版块和标签浏览帖子", "查看最近回复，或筛选还没有人回答的问题", False), 4.8),
        (make_feature_slide(2, "02-peek-drawer.png", "02 交互", "右侧悬浮速览窗 · 零刷新高频互动", "免跳转预览正文与热评 · 实时广场聊天与弹幕 · 顶部通知铃铛与快捷键导航", False), 4.5),
        (make_feature_slide(3, "03-knowledge-graph.png", "03 图谱", "在知识图谱中查看帖子之间的引用", "单帖可导出为 Markdown，Obsidian 压缩包最多包含 20 篇帖子", False), 5.0),
        (make_feature_slide(4, "04-debate-arena.png", "04 辩论", "Kialo 风格正反辩论台 × 贴吧楼中楼 × 段落边注", "正反势能天平 · 只看楼主 · 划词引用 · 经验悬赏问答 · 单帖 Markdown 导出", False), 5.0),
        (make_feature_slide(5, "05-search-clean.png", "05 搜索", "零 ES 依赖的中英文混合站内搜索", "PostgreSQL 全文召回 + Go 多字段精排 · 综合推荐 / 精准匹配 / 最新活跃", False), 4.0),
        (make_feature_slide(6, "06-dark-mode-more.png", "06 多端", "深浅主题 · GitHub / QQ / 微信登录 · 多端入口", "Linux Docker + 移动端 PWA / Capacitor + 7MB Windows 原生 WebView2 桌面端", True), 4.5),
        (make_outro_slide(), 4.8),
    ]

    # Build individual animated clips with gentle zoom-in motion
    clips = []
    for i, (slide_path, dur) in enumerate(slides):
        clip = TMP_DIR / f"clip_{i:02d}.mp4"
        frames = int(dur * 30)
        vf = (
            f"scale=2112:1188,"
            f"zoompan=z='min(zoom+0.00045,1.06)':x='iw/2-(iw/zoom/2)':y='ih/2-(ih/zoom/2)':d={frames}:s=1920x1080:fps=30,"
            f"format=yuv420p"
        )
        run([
            "ffmpeg", "-y", "-loop", "1", "-i", str(slide_path),
            "-vf", vf, "-t", f"{dur:.2f}",
            "-c:v", "libx264", "-preset", "medium", "-crf", "20", "-pix_fmt", "yuv420p",
            str(clip),
        ])
        clips.append((clip, dur))

    # Stitch clips with smooth 0.55s xfade transitions + clean ambient chime silence audio track (for universal player compatibility)
    fade = 0.55
    inputs = []
    for clip, _ in clips:
        inputs += ["-i", str(clip)]

    filter_parts = []
    offset = clips[0][1] - fade
    prev = "[0:v]"
    for i in range(1, len(clips)):
        out_label = f"[v{i}]" if i < len(clips) - 1 else "[vout]"
        filter_parts.append(f"{prev}[{i}:v]xfade=transition=fade:duration={fade:.2f}:offset={offset:.2f}{out_label}")
        prev = out_label
        offset += clips[i][1] - fade

    total_dur = sum(d for _, d in clips) - fade * (len(clips) - 1)
    promo_mp4 = PROMO_DIR / "agora-promo.mp4"
    run([
        "ffmpeg", "-y",
        *inputs,
        "-f", "lavfi", "-t", f"{total_dur:.2f}", "-i", "anullsrc=channel_layout=stereo:sample_rate=44100",
        "-filter_complex", ";".join(filter_parts),
        "-map", "[vout]", "-map", f"{len(clips)}:a",
        "-c:v", "libx264", "-preset", "medium", "-crf", "21", "-pix_fmt", "yuv420p",
        "-c:a", "aac", "-b:a", "96k", "-shortest", "-movflags", "+faststart",
        str(promo_mp4),
    ])

    # Generate lightweight crisp README Preview GIF (880px wide, 6 key slides, ~11 seconds)
    gif_slides = [slides[0][0], slides[1][0], slides[2][0], slides[3][0], slides[4][0], slides[6][0]]
    gif_concat = TMP_DIR / "gif_list.txt"
    with gif_concat.open("w") as f:
        for p in gif_slides:
            f.write(f"file '{p.name}'\n")
            f.write("duration 1.8\n")
        f.write(f"file '{gif_slides[-1].name}'\n")

    palette = TMP_DIR / "palette.png"
    preview_gif = MEDIA_DIR / "agora-preview.gif"
    run([
        "ffmpeg", "-y", "-f", "concat", "-safe", "0", "-i", str(gif_concat),
        "-vf", "fps=6,scale=880:-1:flags=lanczos,palettegen=max_colors=160:stats_mode=diff",
        str(palette),
    ])
    run([
        "ffmpeg", "-y", "-f", "concat", "-safe", "0", "-i", str(gif_concat),
        "-i", str(palette),
        "-lavfi", "fps=6,scale=880:-1:flags=lanczos[x];[x][1:v]paletteuse=dither=bayer:bayer_scale=3",
        str(preview_gif),
    ])

    print(f"DONE! MP4={promo_mp4.stat().st_size} bytes, GIF={preview_gif.stat().st_size} bytes")


if __name__ == "__main__":
    main()
