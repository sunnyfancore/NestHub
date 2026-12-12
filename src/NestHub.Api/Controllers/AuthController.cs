using Microsoft.AspNetCore.Authorization;
using Microsoft.AspNetCore.Mvc;
using Microsoft.AspNetCore.RateLimiting;
using NestHub.Api.Contracts.Auth;
using NestHub.Api.Infrastructure.MultiTenancy;
using NestHub.Api.Services;

namespace NestHub.Api.Controllers;

[ApiController]
[Route("api/auth")]
public sealed class AuthController : ControllerBase
{
    private readonly AuthService _authService;
    private readonly TenantContextAccessor _tenantContextAccessor;
    private readonly IConfiguration _configuration;

    public AuthController(AuthService authService, TenantContextAccessor tenantContextAccessor, IConfiguration configuration)
    {
        _authService = authService;
        _tenantContextAccessor = tenantContextAccessor;
        _configuration = configuration;
    }

    /// <summary>按客户端地址限制登录尝试。</summary>
    [EnableRateLimiting("auth-login")]
    [HttpPost("login")]
    public async Task<ActionResult<AuthResponse>> Login([FromBody] LoginRequest request)
    {
        try
        {
            return Ok(await _authService.LoginAsync(request));
        }
        catch (InvalidOperationException ex)
        {
            return BadRequest(new { message = ex.Message });
        }
    }

    /// <summary>续期时再次核验原令牌版本，防止撤销后签发新会话。</summary>
    [HttpPost("renew")]
    [Authorize]
    public async Task<ActionResult<AuthResponse>> RenewToken()
    {
        var ctx = _tenantContextAccessor.Current;
        if (ctx is null)
        {
            return Unauthorized();
        }

        try
        {
            return Ok(await _authService.RenewTokenAsync(ctx, TenantContextMiddleware.GetTokenVersion(User)));
        }
        catch (InvalidOperationException ex)
        {
            return BadRequest(new { message = ex.Message });
        }
    }

    [HttpPost("change-password")]
    [Authorize]
    public async Task<IActionResult> ChangePassword([FromBody] ChangePasswordRequest request)
    {
        var ctx = _tenantContextAccessor.Current;
        if (ctx is null)
        {
            return Unauthorized();
        }

        try
        {
            await _authService.ChangePasswordAsync(ctx.UserId, request.CurrentPassword, request.NewPassword);
            return Ok(new { message = "密码已修改。" });
        }
        catch (InvalidOperationException ex)
        {
            return BadRequest(new { message = ex.Message });
        }
    }

    /// <summary>申请密码重置，新旧路由共享限流额度。</summary>
    [EnableRateLimiting("auth-reset")]
    [HttpPost("forgot-password")]
    [HttpPost("request-reset")]
    public async Task<IActionResult> RequestReset([FromBody] ResetPasswordRequest request)
    {
        try
        {
            var resetUrl = BuildResetConfirmUrl();
            await _authService.RequestPasswordResetAsync(request.Email, resetUrl);
            return Ok(new { message = "如果该邮箱已注册，您将收到一封重置密码的邮件。" });
        }
        catch (InvalidOperationException ex)
        {
            return BadRequest(new { message = ex.Message });
        }
    }

    /// <summary>消费一次性重置令牌，新旧路由共享限流额度。</summary>
    [EnableRateLimiting("auth-reset")]
    [HttpPost("reset-password")]
    [HttpPost("confirm-reset")]
    public async Task<IActionResult> ConfirmReset([FromBody] ConfirmResetPasswordRequest request)
    {
        try
        {
            await _authService.ConfirmPasswordResetAsync(request.Token, request.NewPassword);
            return Ok(new { message = "密码已重置，请使用新密码登录。" });
        }
        catch (InvalidOperationException ex)
        {
            return BadRequest(new { message = ex.Message });
        }
    }

    private string BuildResetConfirmUrl()
    {
        var configured = _configuration["App:PublicBaseUrl"]?.Trim();
        if (!string.IsNullOrEmpty(configured))
        {
            if (Uri.TryCreate(configured, UriKind.Absolute, out var trusted)
                && (trusted.Scheme == Uri.UriSchemeHttp || trusted.Scheme == Uri.UriSchemeHttps)
                && string.IsNullOrEmpty(trusted.UserInfo))
            {
                return $"{trusted.GetLeftPart(UriPartial.Authority)}{trusted.AbsolutePath.TrimEnd('/')}/reset-password/confirm";
            }
            throw new InvalidOperationException("站点公开地址配置（App:PublicBaseUrl）无效。");
        }

        var scheme = string.Equals(Request.Scheme, Uri.UriSchemeHttps, StringComparison.OrdinalIgnoreCase)
            ? Uri.UriSchemeHttps
            : Uri.UriSchemeHttp;
        var host = Request.Host;
        if (!host.HasValue || string.IsNullOrWhiteSpace(host.Host) || Uri.CheckHostName(host.Host) == UriHostNameType.Unknown)
        {
            throw new InvalidOperationException("无法确定可信的站点地址，请在配置中设置 App__PublicBaseUrl。");
        }
        var portPart = host.Port.HasValue ? $":{host.Port.Value}" : string.Empty;
        return $"{scheme}://{host.Host}{portPart}/reset-password/confirm";
    }
}
