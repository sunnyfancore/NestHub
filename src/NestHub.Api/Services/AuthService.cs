using System.Security.Cryptography;
using System.Text;
using FreeSql;
using Microsoft.AspNetCore.Identity;
using NestHub.Api.Contracts.Auth;
using NestHub.Api.Contracts.Profile;
using NestHub.Api.Domain.Entities;
using NestHub.Api.Infrastructure.MultiTenancy;
using NestHub.Api.Infrastructure.Security;

namespace NestHub.Api.Services;

public sealed class AuthService
{
    private readonly IFreeSql _orm;
    private readonly IPasswordHasher<Tenant> _passwordHasher;
    private readonly JwtTokenService _jwtTokenService;
    private readonly EmailService _emailService;
    private readonly TenantSessionCache _sessions;

    public AuthService(
        IFreeSql orm,
        IPasswordHasher<Tenant> passwordHasher,
        JwtTokenService jwtTokenService,
        EmailService emailService,
        TenantSessionCache sessions)
    {
        _orm = orm;
        _passwordHasher = passwordHasher;
        _jwtTokenService = jwtTokenService;
        _emailService = emailService;
        _sessions = sessions;
    }

    /// <summary>校验登录凭据，只更新最近登录时间。</summary>
    public async Task<AuthResponse> LoginAsync(LoginRequest request)
    {
        var normalizedEmail = request.Email.Trim().ToLowerInvariant();
        var tenant = await _orm.Select<Tenant>().Where(t => t.Email == normalizedEmail).ToOneAsync();
        if (tenant is null || !tenant.IsActive)
        {
            throw new InvalidOperationException("账号不存在或已被禁用。");
        }

        var verifyResult = _passwordHasher.VerifyHashedPassword(tenant, tenant.PasswordHash!, request.Password);
        if (verifyResult == PasswordVerificationResult.Failed)
        {
            throw new InvalidOperationException("邮箱或密码不正确。");
        }

        var updated = await _orm.Update<Tenant>()
            .Where(t => t.Id == tenant.Id && t.IsActive && t.TokenVersion == tenant.TokenVersion)
            .Set(t => t.LastLoginAt, DateTime.UtcNow)
            .ExecuteAffrowsAsync();
        if (updated != 1) throw new InvalidOperationException("账号状态已变更，请重新登录。");

        return BuildAuthResponse(tenant);
    }

    private AuthResponse BuildAuthResponse(Tenant tenant)
    {
        var token = _jwtTokenService.CreateToken(tenant);

        return new AuthResponse
        {
            Token = token.Token,
            ExpiresAtUtc = token.ExpiresAtUtc,
            IsSuperAdmin = tenant.IsSuperAdmin,
            User = new ProfileUserDto
            {
                Id = tenant.Id,
                Email = tenant.Email ?? string.Empty,
                DisplayName = tenant.DisplayName ?? tenant.Name
            },
            Tenant = new ProfileTenantDto
            {
                Id = tenant.Id,
                Name = tenant.Name
            }
        };
    }

    /// <summary>续期不能跨越密码变更或停用产生的版本边界。</summary>
    public async Task<AuthResponse> RenewTokenAsync(TenantContext ctx, int tokenVersion)
    {
        var tenant = await _orm.Select<Tenant>().Where(t => t.Id == ctx.UserId && t.TokenVersion == tokenVersion).ToOneAsync();
        if (tenant is null || !tenant.IsActive)
        {
            throw new InvalidOperationException("账号不存在或已被禁用。");
        }

        return BuildAuthResponse(tenant);
    }

    /// <summary>校验旧密码并在当前版本上原子更新密码和会话版本。</summary>
    public async Task ChangePasswordAsync(Guid tenantId, string currentPassword, string newPassword)
    {
        var tenant = await _orm.Select<Tenant>().Where(t => t.Id == tenantId).ToOneAsync();
        if (tenant is null)
        {
            throw new InvalidOperationException("账号不存在。");
        }

        var verifyResult = _passwordHasher.VerifyHashedPassword(tenant, tenant.PasswordHash!, currentPassword);
        if (verifyResult == PasswordVerificationResult.Failed)
        {
            throw new InvalidOperationException("当前密码不正确。");
        }

        var hash = _passwordHasher.HashPassword(tenant, newPassword);
        var changed = await _orm.Update<Tenant>()
            .Where(t => t.Id == tenantId && t.TokenVersion == tenant.TokenVersion && t.IsActive)
            .Set(t => t.PasswordHash, hash)
            .Set(t => t.UpdatedAt, DateTime.UtcNow)
            .Set(t => t.TokenVersion + 1)
            .ExecuteAffrowsAsync();
        if (changed != 1) throw new InvalidOperationException("账号状态已变更，请重新登录。");
        _sessions.Invalidate(tenantId);
    }

    private static string HashResetToken(string token) =>
        Convert.ToHexString(SHA256.HashData(Encoding.UTF8.GetBytes(token)));

    /// <summary>仅邮件使用原始重置令牌，数据库保存其 SHA-256 摘要。</summary>
    public async Task RequestPasswordResetAsync(string email, string resetUrl)
    {
        var normalizedEmail = email.Trim().ToLowerInvariant();
        var tenant = await _orm.Select<Tenant>().Where(t => t.Email == normalizedEmail).ToOneAsync();
        if (tenant is null)
        {
            return;
        }

        var token = Convert.ToHexString(RandomNumberGenerator.GetBytes(32));
        var resetToken = new PasswordResetToken
        {
            Id = Guid.NewGuid(),
            UserId = tenant.Id,
            Token = HashResetToken(token),
            ExpiresAt = DateTime.UtcNow.AddMinutes(30),
            IsUsed = false,
            CreatedAt = DateTime.UtcNow
        };

        _orm.Transaction(() =>
        {
            _orm.Update<PasswordResetToken>()
                .Where(t => t.UserId == tenant.Id && !t.IsUsed)
                .Set(t => t.IsUsed, true)
                .ExecuteAffrows();
            _orm.Insert(resetToken).ExecuteAffrows();
        });
        await _emailService.SendPasswordResetEmailAsync(tenant.Email!, token, resetUrl);
    }

    /// <summary>在同一事务内消费未过期的令牌、重置密码并撤销会话。</summary>
    public async Task ConfirmPasswordResetAsync(string token, string newPassword)
    {
        var digest = HashResetToken(token);
        var resetToken = await _orm.Select<PasswordResetToken>()
            .Where(t => t.Token == digest && !t.IsUsed && t.ExpiresAt > DateTime.UtcNow)
            .ToOneAsync();

        if (resetToken is null)
        {
            throw new InvalidOperationException("重置链接无效或已过期。");
        }

        var tenant = await _orm.Select<Tenant>().Where(t => t.Id == resetToken.UserId).ToOneAsync();
        if (tenant is null)
        {
            throw new InvalidOperationException("账号不存在。");
        }

        var hash = _passwordHasher.HashPassword(tenant, newPassword);
        _orm.Transaction(() =>
        {
            var now = DateTime.UtcNow;
            var consumed = _orm.Update<PasswordResetToken>()
                .Where(t => t.Id == resetToken.Id && !t.IsUsed && t.ExpiresAt > now)
                .Set(t => t.IsUsed, true)
                .ExecuteAffrows();
            if (consumed != 1) throw new InvalidOperationException("重置链接无效或已过期。");

            var changed = _orm.Update<Tenant>()
                .Where(t => t.Id == tenant.Id && t.TokenVersion == tenant.TokenVersion)
                .Set(t => t.PasswordHash, hash)
                .Set(t => t.UpdatedAt, now)
                .Set(t => t.TokenVersion + 1)
                .ExecuteAffrows();
            if (changed != 1) throw new InvalidOperationException("账号状态已变更，请重新申请重置。");
        });
        _sessions.Invalidate(tenant.Id);
    }
}
