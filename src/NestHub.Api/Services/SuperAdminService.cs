using FreeSql;
using Microsoft.AspNetCore.Identity;
using NestHub.Api.Contracts.Admin;
using NestHub.Api.Domain.Entities;
using NestHub.Api.Infrastructure.MultiTenancy;

namespace NestHub.Api.Services;

public sealed class SuperAdminService
{
    private readonly IFreeSql _orm;
    private readonly PortalCacheService _portalCache;
    private readonly IPasswordHasher<Tenant> _passwordHasher;
    private readonly TenantSessionCache _sessions;

    public SuperAdminService(IFreeSql orm, IPasswordHasher<Tenant> passwordHasher, PortalCacheService portalCache, TenantSessionCache sessions)
    {
        _orm = orm;
        _sessions = sessions;
        _portalCache = portalCache;
        _passwordHasher = passwordHasher;
    }

    public async Task<IReadOnlyCollection<AdminTenantDto>> GetTenantsAsync()
    {
        var tenants = await _orm.Select<Tenant>()
            .DisableGlobalFilter("TenantFilter")
            .Where(t => t.Id != Tenant.PublicTenantId)
            .OrderBy(t => t.CreatedAt)
            .ToListAsync();

        var counts = await _orm.Select<Bookmark>()
            .DisableGlobalFilter("TenantFilter")
            .GroupBy(bookmark => bookmark.TenantId)
            .ToListAsync(group => new { TenantId = group.Key, Count = group.Count() });
        var countMap = counts.ToDictionary(item => item.TenantId, item => item.Count);

        return tenants.Select(t => new AdminTenantDto
        {
            Id = t.Id,
            Name = t.Name,
            DisplayName = t.DisplayName,
            Email = t.Email,
            IsActive = t.IsActive,
            IsSuperAdmin = t.IsSuperAdmin,
            CreatedAt = t.CreatedAt,
            LinkCount = countMap.GetValueOrDefault(t.Id, 0)
        }).ToList();
    }

    private static void ValidatePassword(string password)
    {
        if (password is not { Length: >= 6 and <= 100 })
            throw new InvalidOperationException("密码长度需为 6 到 100 个字符。");
    }

    /// <summary>在同一事务内创建租户及其默认站点。</summary>
    public async Task<AdminTenantDto> CreateTenantAsync(CreateTenantRequest request)
    {
        ValidatePassword(request.Password);
        var normalizedEmail = request.Email.Trim().ToLowerInvariant();
        var exists = await _orm.Select<Tenant>().DisableGlobalFilter("TenantFilter").Where(t => t.Email == normalizedEmail).AnyAsync();
        if (exists)
        {
            throw new InvalidOperationException("该邮箱已被使用。");
        }

        var now = DateTime.UtcNow;
        var tenant = new Tenant
        {
            Id = Guid.NewGuid(),
            Name = request.Name.Trim(),
            Email = normalizedEmail,
            DisplayName = request.DisplayName?.Trim() ?? request.Name.Trim(),
            IsActive = true,
            CreatedAt = now,
            UpdatedAt = now
        };
        tenant.PasswordHash = _passwordHasher.HashPassword(tenant, request.Password);

        var setting = new SiteSetting
        {
            Id = Guid.NewGuid(),
            TenantId = tenant.Id,
            Title = request.Name.Trim(),
            Subtitle = "为团队与设备准备的一站式导航门户。",
            LogoText = request.Name.Trim()[..Math.Min(1, request.Name.Trim().Length)].ToUpperInvariant(),
            ThemeName = "default2",
            CreatedAt = now,
            UpdatedAt = now
        };
        _orm.Transaction(() =>
        {
            _orm.Insert(tenant).ExecuteAffrows();
            _orm.Insert(setting).ExecuteAffrows();
        });
        _portalCache.InvalidateTenant(tenant.Id);

        return new AdminTenantDto
        {
            Id = tenant.Id,
            Name = tenant.Name,
            DisplayName = tenant.DisplayName,
            Email = tenant.Email,
            IsActive = tenant.IsActive,
            IsSuperAdmin = tenant.IsSuperAdmin,
            CreatedAt = tenant.CreatedAt,
            LinkCount = 0
        };
    }

    /// <summary>仅停用时递增会话版本，重新启用后旧令牌仍然失效。</summary>
    public async Task ToggleTenantActiveAsync(Guid tenantId)
    {
        var tenant = await _orm.Select<Tenant>().DisableGlobalFilter("TenantFilter").Where(t => t.Id == tenantId).ToOneAsync();
        if (tenant is null) throw new InvalidOperationException("租户不存在。");
        if (tenant.IsSuperAdmin) throw new InvalidOperationException("不能禁用超级管理员。");

        var update = _orm.Update<Tenant>()
            .Where(t => t.Id == tenantId && !t.IsSuperAdmin && t.IsActive == tenant.IsActive)
            .Set(t => t.IsActive, !tenant.IsActive)
            .Set(t => t.UpdatedAt, DateTime.UtcNow);
        if (tenant.IsActive) update.Set(t => t.TokenVersion + 1);
        if (await update.ExecuteAffrowsAsync() != 1) throw new InvalidOperationException("租户状态已变更，请刷新。");
        _sessions.Invalidate(tenantId);
        _portalCache.InvalidateTenant(tenant.Id);
    }

    /// <summary>管理员重置密码时一并撤销已有会话。</summary>
    public async Task ResetPasswordAsync(Guid tenantId, string newPassword)
    {
        ValidatePassword(newPassword);
        var tenant = await _orm.Select<Tenant>().DisableGlobalFilter("TenantFilter").Where(t => t.Id == tenantId).ToOneAsync();
        if (tenant is null) throw new InvalidOperationException("租户不存在。");

        var hash = _passwordHasher.HashPassword(tenant, newPassword);
        var changed = await _orm.Update<Tenant>()
            .Where(t => t.Id == tenantId)
            .Set(t => t.PasswordHash, hash)
            .Set(t => t.UpdatedAt, DateTime.UtcNow)
            .Set(t => t.TokenVersion + 1)
            .ExecuteAffrowsAsync();
        if (changed != 1) throw new InvalidOperationException("租户不存在。");
        _sessions.Invalidate(tenantId);
    }

    /// <summary>将租户和对应站点的改名操作一起提交。</summary>
    public async Task UpdateTenantAsync(Guid tenantId, string name, string? displayName)
    {
        var tenant = await _orm.Select<Tenant>().DisableGlobalFilter("TenantFilter").Where(t => t.Id == tenantId).ToOneAsync();
        if (tenant is null) throw new InvalidOperationException("租户不存在。");

        var title = name.Trim();
        var display = string.IsNullOrWhiteSpace(displayName) ? null : displayName.Trim();
        var now = DateTime.UtcNow;
        _orm.Transaction(() =>
        {
            _orm.Update<Tenant>().Where(t => t.Id == tenantId)
                .Set(t => t.Name, title)
                .Set(t => t.DisplayName, display)
                .Set(t => t.UpdatedAt, now)
                .ExecuteAffrows();
            _orm.Update<SiteSetting>().DisableGlobalFilter("TenantFilter")
                .Where(s => s.TenantId == tenantId)
                .Set(s => s.Title, title)
                .Set(s => s.UpdatedAt, now)
                .ExecuteAffrows();
        });
        _portalCache.InvalidateTenant(tenantId);
    }
}
