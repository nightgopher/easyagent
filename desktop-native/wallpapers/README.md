# 内置壁纸

`mist.webp` 与 `dusk.webp` 于 2026-10-29 使用 Codex 内置 imagegen 生成，作为 EasyAgent 内置素材随仓库提供。原始生成结果转换为 WebP（质量 84），没有外部照片或品牌素材。应用通过 `go:embed` 加载，不依赖网络。

生成提示：

- `mist.webp`: “Use case: photorealistic-natural. Asset type: static desktop wallpaper for a native coding assistant, landscape 16:9. Create one calm, elegant photograph of layered blue-green mountain ridges dissolving into cool morning mist, distant horizon in the upper third, spacious smooth subdued sky. Natural atmospheric perspective, fine photographic texture, cool teal and slate colors, low contrast, no dramatic sun, no foreground objects, no text, no logo, no watermark, no border, no UI. Wide continuous composition suitable for cover cropping. Quiet landscape with broad areas that remain unobtrusive behind translucent app content.”
- `dusk.webp`: “Use case: photorealistic-natural. Asset type: static desktop wallpaper for a native coding assistant, landscape 16:9. Create one refined quiet photograph of a wide calm ocean at dusk, a thin soft pale apricot horizon, subdued mauve and blue evening sky, gentle water reflecting the sky. Restrained natural colors and low contrast, broad peaceful continuous space, no boats, no people, no buildings, no bright sun, no text, no logo, no watermark, no border, no UI. Horizon slightly above center, suitable for cover cropping and unobtrusive beneath translucent app content.”

`deepseek_fish.webp`（“大肥鱼”）与 `deepseek_fish_chibi.webp`（“小肥鱼”）于 2026-12-19 加入，使用 Gemini 结合深海鲸鱼娘参考图重绘为暗调 16:9 横屏工作区壁纸（人物居中右侧、左侧大面积深蓝水面留白），经 2x Lanczos 锐化升采样至 2688×1512 后转为 WebP（质量 90），随应用通过 `go:embed` 加载，不依赖网络。

`rice.webp`（“小肥鱼干饭”）基于小肥鱼原画和 EASY-13 的透明吃饭图层制作。10 × 10 帧图集，每格 320 × 384，按行排列。0–63 为吃饭，64–75 为歪头，76–87 为打盹，88–99 为眯眼笑。贴回 2688 × 1512 底图的区域为 (1840, 460, 660, 792)。客户端只在选中时解码，投喂爱心由 MyGo 绘制。无需视频播放器或外部动画工具。
