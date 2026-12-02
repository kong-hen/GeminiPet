import CoreGraphics
import Foundation
import ImageIO
import UniformTypeIdentifiers

func clamp(_ v: CGFloat, _ lo: CGFloat, _ hi: CGFloat) -> CGFloat {
    return min(max(v, lo), hi)
}

func makeSquirclePath(centerX: CGFloat, centerY: CGFloat, size: CGFloat, exponent n: CGFloat = 4.9, steps: Int = 720) -> CGPath {
    let path = CGMutablePath()
    let half = size / 2.0
    let power = 2.0 / n

    for i in 0..<steps {
        let theta = (CGFloat(i) / CGFloat(steps)) * 2.0 * CGFloat.pi
        let c = cos(theta)
        let s = sin(theta)
        let x = centerX + half * (c >= 0 ? 1.0 : -1.0) * pow(abs(c), power)
        let y = centerY + half * (s >= 0 ? 1.0 : -1.0) * pow(abs(s), power)
        if i == 0 {
            path.move(to: CGPoint(x: x, y: y))
        } else {
            path.addLine(to: CGPoint(x: x, y: y))
        }
    }
    path.closeSubpath()
    return path
}

func makeSparklePath(center: CGPoint, radius: CGFloat, waistRatio: CGFloat = 0.22) -> CGPath {
    let path = CGMutablePath()
    let r = radius
    let w = radius * waistRatio
    let top = CGPoint(x: center.x, y: center.y + r)
    let right = CGPoint(x: center.x + r, y: center.y)
    let bottom = CGPoint(x: center.x, y: center.y - r)
    let left = CGPoint(x: center.x - r, y: center.y)

    path.move(to: top)
    path.addQuadCurve(to: right, control: CGPoint(x: center.x + w, y: center.y + w))
    path.addQuadCurve(to: bottom, control: CGPoint(x: center.x + w, y: center.y - w))
    path.addQuadCurve(to: left, control: CGPoint(x: center.x - w, y: center.y - w))
    path.addQuadCurve(to: top, control: CGPoint(x: center.x - w, y: center.y + w))
    path.closeSubpath()
    return path
}

func rgba(_ r: CGFloat, _ g: CGFloat, _ b: CGFloat, _ a: CGFloat = 1.0) -> CGColor {
    return CGColor(srgbRed: r / 255.0, green: g / 255.0, blue: b / 255.0, alpha: a)
}

func drawLinearGradient(_ ctx: CGContext, colors: [CGColor], locations: [CGFloat], start: CGPoint, end: CGPoint) {
    let space = CGColorSpace(name: CGColorSpace.sRGB)!
    guard let grad = CGGradient(colorsSpace: space, colors: colors as CFArray, locations: locations) else { return }
    ctx.drawLinearGradient(grad, start: start, end: end, options: [.drawsBeforeStartLocation, .drawsAfterEndLocation])
}

func drawRadialGlow(_ ctx: CGContext, center: CGPoint, radius: CGFloat, innerColor: CGColor, outerColor: CGColor) {
    let space = CGColorSpace(name: CGColorSpace.sRGB)!
    guard let grad = CGGradient(colorsSpace: space, colors: [innerColor, outerColor] as CFArray, locations: [0.0, 1.0]) else { return }
    ctx.drawRadialGradient(grad, startCenter: center, startRadius: 0, endCenter: center, endRadius: radius, options: [.drawsAfterEndLocation])
}

let canvasSize = 1024
let cs = CGColorSpace(name: CGColorSpace.sRGB)!
let bitmapInfo = CGBitmapInfo(rawValue: CGImageAlphaInfo.premultipliedLast.rawValue)

guard let ctx = CGContext(
    data: nil,
    width: canvasSize,
    height: canvasSize,
    bitsPerComponent: 8,
    bytesPerRow: canvasSize * 4,
    space: cs,
    bitmapInfo: bitmapInfo.rawValue
) else {
    fatalError("无法创建 CGContext")
}

ctx.setAllowsAntialiasing(true)
ctx.setShouldAntialias(true)
ctx.interpolationQuality = .high
ctx.clear(CGRect(x: 0, y: 0, width: canvasSize, height: canvasSize))

// macOS HIG：1024x1024 画布内主体 Squircle 尺寸为 824x824（四周各留 100px 透明外边距），连续圆角 n = 4.9。
let squirclePath = makeSquirclePath(centerX: 512, centerY: 512, size: 824, exponent: 4.9)

// 1. 绘制外部柔和悬浮投影（非翻转坐标系中 height < 0 表示向下投影）
ctx.saveGState()
ctx.setShadow(offset: CGSize(width: 0, height: -14), blur: 28, color: rgba(8, 15, 36, 0.34))
ctx.addPath(squirclePath)
ctx.setFillColor(rgba(15, 23, 42, 1.0))
ctx.fillPath()
ctx.restoreGState()

// 2. 裁切至 Squircle 内部并绘制深空星空渐变底色与微光星云
ctx.saveGState()
ctx.addPath(squirclePath)
ctx.clip()

drawLinearGradient(
    ctx,
    colors: [rgba(11, 18, 38, 1.0), rgba(26, 27, 75, 1.0), rgba(49, 46, 129, 1.0)],
    locations: [0.0, 0.52, 1.0],
    start: CGPoint(x: 160, y: 120),
    end: CGPoint(x: 880, y: 900)
)

// 柔和天青与暖金径向微光，营造深夜星空的通透纵深感
drawRadialGlow(ctx, center: CGPoint(x: 370, y: 560), radius: 390, innerColor: rgba(56, 189, 248, 0.22), outerColor: rgba(56, 189, 248, 0.0))
drawRadialGlow(ctx, center: CGPoint(x: 685, y: 685), radius: 310, innerColor: rgba(251, 191, 36, 0.16), outerColor: rgba(251, 191, 36, 0.0))
drawRadialGlow(ctx, center: CGPoint(x: 512, y: 240), radius: 320, innerColor: rgba(99, 102, 241, 0.20), outerColor: rgba(99, 102, 241, 0.0))

// 3. 轻柔外围星轨细环
ctx.saveGState()
ctx.setStrokeColor(rgba(186, 230, 253, 0.18))
ctx.setLineWidth(4.0)
ctx.setLineCap(.round)
ctx.setLineDash(phase: 0, lengths: [14, 16])
ctx.addEllipse(in: CGRect(x: 512 - 280, y: 512 - 280, width: 560, height: 560))
ctx.strokePath()
ctx.restoreGState()

// 4. 新月主体（在独立 Transparency Layer 中使用圆差集挖空，保证边缘绝对圆滑）
ctx.saveGState()
ctx.setShadow(offset: CGSize(width: 0, height: -4), blur: 20, color: rgba(56, 189, 248, 0.35))
ctx.beginTransparencyLayer(auxiliaryInfo: nil)

let moonOuterCenter = CGPoint(x: 472, y: 478)
let moonOuterRadius: CGFloat = 198
let moonCutCenter = CGPoint(x: 550, y: 544)
let moonCutRadius: CGFloat = 172

ctx.saveGState()
ctx.addEllipse(in: CGRect(
    x: moonOuterCenter.x - moonOuterRadius,
    y: moonOuterCenter.y - moonOuterRadius,
    width: moonOuterRadius * 2,
    height: moonOuterRadius * 2
))
ctx.clip()
drawLinearGradient(
    ctx,
    colors: [rgba(186, 230, 253, 1.0), rgba(56, 189, 248, 1.0), rgba(129, 140, 248, 1.0)],
    locations: [0.0, 0.45, 1.0],
    start: CGPoint(x: 290, y: 660),
    end: CGPoint(x: 610, y: 280)
)
ctx.restoreGState()

ctx.saveGState()
ctx.setBlendMode(.clear)
ctx.addEllipse(in: CGRect(
    x: moonCutCenter.x - moonCutRadius,
    y: moonCutCenter.y - moonCutRadius,
    width: moonCutRadius * 2,
    height: moonCutRadius * 2
))
ctx.fillPath()
ctx.restoreGState()

ctx.endTransparencyLayer()
ctx.restoreGState()

// 5. 双子星连接轨迹
ctx.saveGState()
ctx.setStrokeColor(rgba(186, 230, 253, 0.42))
ctx.setLineWidth(5.5)
ctx.setLineCap(.round)
ctx.move(to: CGPoint(x: 562, y: 542))
ctx.addQuadCurve(to: CGPoint(x: 672, y: 656), control: CGPoint(x: 626, y: 586))
ctx.strokePath()
ctx.restoreGState()

// 6. 主星（暖金四角星）
let mainStarCenter = CGPoint(x: 672, y: 656)
let mainStarPath = makeSparklePath(center: mainStarCenter, radius: 84, waistRatio: 0.22)
ctx.saveGState()
ctx.setShadow(offset: CGSize(width: 0, height: 0), blur: 24, color: rgba(251, 191, 36, 0.55))
ctx.addPath(mainStarPath)
ctx.clip()
drawLinearGradient(
    ctx,
    colors: [rgba(254, 249, 195, 1.0), rgba(253, 224, 71, 1.0), rgba(245, 158, 11, 1.0)],
    locations: [0.0, 0.48, 1.0],
    start: CGPoint(x: 612, y: 718),
    end: CGPoint(x: 732, y: 594)
)
ctx.restoreGState()

// 7. 伴星（冰蓝四角星）
let subStarCenter = CGPoint(x: 562, y: 542)
let subStarPath = makeSparklePath(center: subStarCenter, radius: 46, waistRatio: 0.24)
ctx.saveGState()
ctx.setShadow(offset: CGSize(width: 0, height: 0), blur: 16, color: rgba(125, 211, 252, 0.55))
ctx.addPath(subStarPath)
ctx.clip()
drawLinearGradient(
    ctx,
    colors: [rgba(240, 249, 255, 1.0), rgba(125, 211, 252, 1.0), rgba(56, 189, 248, 1.0)],
    locations: [0.0, 0.55, 1.0],
    start: CGPoint(x: 530, y: 576),
    end: CGPoint(x: 594, y: 508)
)
ctx.restoreGState()

// 8. 细腻星尘微粒（避开新月本体，保持星月边缘纯净）
let dusts: [(CGFloat, CGFloat, CGFloat, CGColor)] = [
    (718, 456, 10.5, rgba(125, 211, 252, 0.88)),
    (360, 272, 8.0, rgba(253, 224, 71, 0.85)),
    (320, 684, 6.5, rgba(224, 242, 254, 0.72)),
]
for (dx, dy, dr, dc) in dusts {
    ctx.setFillColor(dc)
    ctx.fillEllipse(in: CGRect(x: dx - dr, y: dy - dr, width: dr * 2, height: dr * 2))
}

// 9. Squircle 内部玻璃边缘微高光描边（增强 Dock 立体质感）
let innerRimPath = makeSquirclePath(centerX: 512, centerY: 512, size: 821, exponent: 4.9)
ctx.saveGState()
ctx.addPath(innerRimPath)
ctx.setLineWidth(3.0)
ctx.replacePathWithStrokedPath()
ctx.clip()
drawLinearGradient(
    ctx,
    colors: [rgba(255, 255, 255, 0.36), rgba(255, 255, 255, 0.10), rgba(148, 163, 184, 0.16)],
    locations: [0.0, 0.45, 1.0],
    start: CGPoint(x: 512, y: 924),
    end: CGPoint(x: 512, y: 100)
)
ctx.restoreGState()

ctx.restoreGState() // 退出 Squircle clip

guard let cgImage = ctx.makeImage() else {
    fatalError("导出 CGImage 失败")
}

let outputURL = URL(fileURLWithPath: "build/appicon.png")
guard let dest = CGImageDestinationCreateWithURL(outputURL as CFURL, UTType.png.identifier as CFString, 1, nil) else {
    fatalError("无法创建 PNG 目标文件")
}
CGImageDestinationAddImage(dest, cgImage, nil)
if !CGImageDestinationFinalize(dest) {
    fatalError("写入 build/appicon.png 失败")
}
print("Generated smooth macOS squircle icon at build/appicon.png (1024x1024)")
