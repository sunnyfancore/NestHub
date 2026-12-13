using System.Text;
using System.Text.RegularExpressions;
using Microsoft.AspNetCore.Authorization;
using Microsoft.AspNetCore.Mvc;
using NestHub.Api.Contracts.Portal;
using NestHub.Api.Infrastructure.MultiTenancy;
using NestHub.Api.Services;

namespace NestHub.Api.Controllers;

[ApiController]
[Authorize]
[Route("api/site")]
public sealed class SiteController : ControllerBase
{
    private readonly SiteSettingService _siteSettingService;
    private readonly TenantContextAccessor _tenantContextAccessor;

    public SiteController(SiteSettingService siteSettingService, TenantContextAccessor tenantContextAccessor)
    {
        _siteSettingService = siteSettingService;
        _tenantContextAccessor = tenantContextAccessor;
    }

    [HttpGet]
    public async Task<IActionResult> Get([FromQuery] Guid? targetTenantId = null)
    {
        var tenantContext = ResolveContext(targetTenantId);
        if (tenantContext is null)
        {
            return Unauthorized();
        }

        return Ok(await _siteSettingService.GetAsync(tenantContext));
    }

    [HttpPut]
    public async Task<IActionResult> Update([FromBody] SaveSiteSettingsRequest request, [FromQuery] Guid? targetTenantId = null)
    {
        var tenantContext = ResolveContext(targetTenantId);
        if (tenantContext is null)
        {
            return Unauthorized();
        }

        try
        {
            return Ok(await _siteSettingService.UpdateAsync(request, tenantContext));
        }
        catch (KeyNotFoundException ex)
        {
            return NotFound(new { message = ex.Message });
        }
    }

    [HttpPatch("search-engine")]
    public async Task<IActionResult> UpdateSearchEngine([FromBody] UpdateSearchEngineRequest request)
    {
        var tenantContext = _tenantContextAccessor.Current;
        if (tenantContext is null)
        {
            return Unauthorized();
        }

        try
        {
            await _siteSettingService.UpdateSearchEngineAsync(request.SearchEngine, tenantContext);
            return Ok(new { searchEngine = request.SearchEngine });
        }
        catch (KeyNotFoundException ex)
        {
            return NotFound(new { message = ex.Message });
        }
    }

    public sealed record ThemeRequest(string ThemeName);

    [HttpPatch("theme")]
    public async Task<IActionResult> UpdateTheme([FromBody] ThemeRequest request)
    {
        var tenantContext = _tenantContextAccessor.Current;
        if (tenantContext is null) return Unauthorized();
        var themes = new[] { "default2", "ocean", "neon", "paper", "lime", "blackgold", "liquid", "directory", "workspace", "launchpad", "sakura", "sunset" };
        if (!themes.Contains(request.ThemeName)) return BadRequest(new { message = "请选择有效的主题。" });
        await _siteSettingService.UpdateThemeAsync(request.ThemeName, tenantContext);
        return Ok(new { themeName = request.ThemeName, tenantId = tenantContext.TenantId });
    }

    [HttpPost("upload-logo")]
    [RequestSizeLimit(5_000_000)]
    public async Task<IActionResult> UploadLogo([FromForm] IFormFile file, [FromQuery] Guid? targetTenantId = null)
    {
        var tenantContext = ResolveContext(targetTenantId);
        if (tenantContext is null)
        {
            return Unauthorized();
        }

        if (file is null || file.Length == 0)
        {
            return BadRequest(new { message = "请选择图片文件。" });
        }

        var allowedTypes = new[] { "image/png", "image/jpeg", "image/gif", "image/svg+xml", "image/webp", "image/x-icon", "image/vnd.microsoft.icon" };
        if (!allowedTypes.Contains(file.ContentType, StringComparer.OrdinalIgnoreCase))
        {
            return BadRequest(new { message = "仅支持 PNG、JPG、GIF、SVG、WebP、ICO 格式。" });
        }

        var ext = Path.GetExtension(file.FileName).ToLowerInvariant();
        if (!LogoExtensionFormats.TryGetValue(ext, out var expectedFormat))
        {
            return BadRequest(new { message = "仅支持 PNG、JPG、GIF、SVG、WebP、ICO 格式。" });
        }

        byte[] content;
        await using (var buffer = new MemoryStream())
        {
            await file.CopyToAsync(buffer, HttpContext.RequestAborted);
            content = buffer.ToArray();
        }

        // 以文件实际内容为准，防止伪造扩展名或 Content-Type 上传任意文件。
        var detectedFormat = DetectImageFormat(content) ?? (expectedFormat == "svg" ? "svg" : null);
        if (detectedFormat is null || detectedFormat != expectedFormat)
        {
            return BadRequest(new { message = "文件内容与图片格式不符。" });
        }

        if (detectedFormat == "svg" && !IsSafeSvg(content))
        {
            return BadRequest(new { message = "SVG 文件包含脚本或不安全内容。" });
        }

        var uploadsDir = Path.Combine(Directory.GetCurrentDirectory(), "AppData", "uploads", "logos");
        Directory.CreateDirectory(uploadsDir);

        // 使用唯一文件名写入新 Logo，数据库更新成功后再清理旧文件，失败时保留原 Logo。
        var prefix = $"{tenantContext.TenantId}.";
        var fileName = $"{prefix}{Guid.NewGuid():N}{ext}";
        var filePath = Path.Combine(uploadsDir, fileName);
        var logoUrl = $"/uploads/logos/{fileName}";

        try
        {
            await System.IO.File.WriteAllBytesAsync(filePath, content, HttpContext.RequestAborted);
            await _siteSettingService.UpdateLogoUrlAsync(tenantContext, logoUrl);
        }
        catch
        {
            try { System.IO.File.Delete(filePath); } catch { /* ignore */ }
            throw;
        }

        foreach (var oldFile in Directory.GetFiles(uploadsDir, $"{prefix}*"))
        {
            if (string.Equals(Path.GetFileName(oldFile), fileName, StringComparison.OrdinalIgnoreCase))
            {
                continue;
            }

            try { System.IO.File.Delete(oldFile); } catch { /* ignore */ }
        }

        return Ok(new { logoUrl });
    }

    private static readonly Dictionary<string, string> LogoExtensionFormats = new(StringComparer.OrdinalIgnoreCase)
    {
        [".png"] = "png",
        [".jpg"] = "jpeg",
        [".jpeg"] = "jpeg",
        [".gif"] = "gif",
        [".webp"] = "webp",
        [".ico"] = "ico",
        [".svg"] = "svg"
    };

    private static readonly Regex[] UnsafeSvgPatterns =
    [
        new(@"<\s*script", RegexOptions.IgnoreCase | RegexOptions.CultureInvariant),
        new(@"\bon\w+\s*=", RegexOptions.IgnoreCase | RegexOptions.CultureInvariant),
        new(@"javascript\s*:", RegexOptions.IgnoreCase | RegexOptions.CultureInvariant),
        new(@"<\s*foreignObject", RegexOptions.IgnoreCase | RegexOptions.CultureInvariant),
        new(@"<\s*iframe", RegexOptions.IgnoreCase | RegexOptions.CultureInvariant),
        new(@"<\s*object", RegexOptions.IgnoreCase | RegexOptions.CultureInvariant),
        new(@"<\s*embed", RegexOptions.IgnoreCase | RegexOptions.CultureInvariant),
        new(@"xlink:href\s*=\s*[""']\s*javascript:", RegexOptions.IgnoreCase | RegexOptions.CultureInvariant),
        // 内部实体声明可拼接出上述关键字，也可能触发实体膨胀，一律拒绝。
        new(@"<!\s*ENTITY", RegexOptions.IgnoreCase | RegexOptions.CultureInvariant)
    ];

    private static ReadOnlySpan<byte> PngSignature => [0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A];
    private static ReadOnlySpan<byte> JpegSignature => [0xFF, 0xD8, 0xFF];
    private static ReadOnlySpan<byte> IcoSignature => [0x00, 0x00, 0x01, 0x00];

    /// <summary>
    /// 根据文件头魔数识别位图格式；无法识别时返回 null。
    /// </summary>
    private static string? DetectImageFormat(ReadOnlySpan<byte> data)
    {
        if (data.StartsWith(PngSignature)) return "png";
        if (data.StartsWith(JpegSignature)) return "jpeg";
        if (data.StartsWith("GIF87a"u8) || data.StartsWith("GIF89a"u8)) return "gif";
        if (data.Length >= 12 && data.StartsWith("RIFF"u8) && data.Slice(8, 4).SequenceEqual("WEBP"u8)) return "webp";
        if (data.StartsWith(IcoSignature)) return "ico";
        return null;
    }

    /// <summary>
    /// 校验 SVG 为纯文本矢量图且不含脚本、事件属性、外部嵌入等可执行内容。
    /// </summary>
    private static bool IsSafeSvg(byte[] data)
    {
        string text;
        try
        {
            using var reader = new StreamReader(new MemoryStream(data), new UTF8Encoding(false, true), detectEncodingFromByteOrderMarks: true);
            text = reader.ReadToEnd();
        }
        catch (DecoderFallbackException)
        {
            return false;
        }

        // 含 NUL 字符通常意味着未声明 BOM 的 UTF-16 等编码，可绕过文本检测，直接拒绝。
        if (text.Contains('\0') || text.IndexOf("<svg", StringComparison.OrdinalIgnoreCase) < 0)
        {
            return false;
        }

        return !UnsafeSvgPatterns.Any(pattern => pattern.IsMatch(text));
    }

    private TenantContext? ResolveContext(Guid? targetTenantId)
    {
        var ctx = _tenantContextAccessor.Current;
        if (ctx is null) return null;

        if (targetTenantId.HasValue && ctx.IsSuperAdmin)
        {
            return ctx with { TenantId = targetTenantId.Value };
        }

        return ctx;
    }
}
