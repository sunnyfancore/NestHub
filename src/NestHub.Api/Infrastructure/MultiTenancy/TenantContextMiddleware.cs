using System.IdentityModel.Tokens.Jwt;
using System.Security.Claims;
using Microsoft.AspNetCore.Http;
using Microsoft.Extensions.Caching.Memory;
using NestHub.Api.Domain.Entities;

namespace NestHub.Api.Infrastructure.MultiTenancy;

/// <summary>短暂缓存启用租户的版本，失效时阻止在途查询回填旧值。</summary>
public sealed class TenantSessionCache(IFreeSql orm, IMemoryCache memory)
{
    private readonly object _gate = new();
    private long _generation;

    internal async Task<bool> IsValidAsync(Guid tenantId, int version, CancellationToken cancellationToken)
    {
        var key = (typeof(TenantSessionCache), tenantId);
        while (true)
        {
            var generation = Volatile.Read(ref _generation);
            if (memory.TryGetValue(key, out int current)) return current == version;

            var session = await orm.Select<Tenant>()
                .Where(t => t.Id == tenantId && t.IsActive)
                .FirstAsync(t => new { t.TokenVersion }, cancellationToken);
            lock (_gate)
            {
                if (generation != _generation) continue;
                if (session is null) return false;
                memory.Set(key, session.TokenVersion, TimeSpan.FromSeconds(10));
                return session.TokenVersion == version;
            }
        }
    }

    internal void Invalidate(Guid tenantId)
    {
        lock (_gate)
        {
            _generation++;
            memory.Remove((typeof(TenantSessionCache), tenantId));
        }
    }
}

public sealed class TenantContextMiddleware
{
    private readonly RequestDelegate _next;
    private readonly TenantContextAccessor _tenantContextAccessor;

    public TenantContextMiddleware(
        RequestDelegate next,
        TenantContextAccessor tenantContextAccessor)
    {
        _next = next;
        _tenantContextAccessor = tenantContextAccessor;
    }

    // 旧 JWT 缺少版本时仅可用于从未撤销过会话的账号。
    internal static int GetTokenVersion(ClaimsPrincipal user) =>
        int.TryParse(user.FindFirstValue("tv") ?? "0", System.Globalization.NumberStyles.None,
            System.Globalization.CultureInfo.InvariantCulture, out var version) ? version : -1;

    /// <summary>只为仍有效且用户与租户一致的会话创建租户上下文。</summary>
    public async Task InvokeAsync(HttpContext context, TenantSessionCache sessions)
    {
        if (context.User.Identity?.IsAuthenticated != true)
        {
            await _next(context);
            return;
        }

        var userIdValue = context.User.FindFirstValue(ClaimTypes.NameIdentifier)
            ?? context.User.FindFirstValue(JwtRegisteredClaimNames.Sub);

        var version = GetTokenVersion(context.User);
        if (!Guid.TryParse(userIdValue, out var userId) ||
            !Guid.TryParse(context.User.FindFirstValue(TenantClaims.TenantId), out var tenantId) ||
            userId != tenantId || version < 0 ||
            !await sessions.IsValidAsync(tenantId, version, context.RequestAborted))
        {
            context.Response.StatusCode = StatusCodes.Status401Unauthorized;
            return;
        }

        var displayName = context.User.FindFirstValue(ClaimTypes.Name) ?? "Unknown";
        var email = context.User.FindFirstValue(ClaimTypes.Email) ?? string.Empty;
        var tenantName = context.User.FindFirstValue(TenantClaims.TenantName) ?? string.Empty;
        var isSuperAdmin = string.Equals(context.User.FindFirstValue(TenantClaims.IsSuperAdmin), "true", StringComparison.OrdinalIgnoreCase);

        _tenantContextAccessor.Set(new TenantContext(userId, tenantId, displayName, email, tenantName, isSuperAdmin));

        try
        {
            await _next(context);
        }
        finally
        {
            _tenantContextAccessor.Clear();
        }
    }
}
