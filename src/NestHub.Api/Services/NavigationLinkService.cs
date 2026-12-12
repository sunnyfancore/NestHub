using FreeSql;
using NestHub.Api.Contracts.Portal;
using NestHub.Api.Domain.Entities;
using NestHub.Api.Infrastructure.MultiTenancy;

namespace NestHub.Api.Services;

public sealed class NavigationLinkService
{
    private readonly IFreeSql _orm;
    private readonly PortalCacheService _portalCache;

    public NavigationLinkService(IFreeSql orm, PortalCacheService portalCache)
    {
        _orm = orm;
        _portalCache = portalCache;
    }

    public async Task<PortalLinkDto> CreateAsync(SavePortalLinkRequest request, TenantContext tenantContext)
    {
        var category = await _orm.Select<Folder>()
            .DisableGlobalFilter("TenantFilter")
            .Where(item => item.Id == request.CategoryId && item.TenantId == tenantContext.TenantId).ToOneAsync();
        if (category is null)
        {
            throw new InvalidOperationException("所属分类不存在。");
        }

        var link = new Bookmark
        {
            Id = Guid.NewGuid(),
            TenantId = tenantContext.TenantId,
            FolderId = request.CategoryId,
            Title = request.Title.Trim(),
            Url = NormalizeHttpUrl(request.Url, "链接地址") ?? throw new InvalidOperationException("链接地址不能为空。"),
            StandbyUrl = NormalizeHttpUrl(request.StandbyUrl, "备用地址"),
            Description = string.IsNullOrWhiteSpace(request.Description) ? null : request.Description.Trim(),
            Tags = string.IsNullOrWhiteSpace(request.Tags) ? null : request.Tags.Trim(),
            IconUrl = string.IsNullOrWhiteSpace(request.IconUrl) ? null : request.IconUrl.Trim(),
            FontIcon = string.IsNullOrWhiteSpace(request.FontIcon) ? null : request.FontIcon.Trim(),
            IsPinned = request.IsPinned,
            SortOrder = request.SortOrder,
            CreatedAt = DateTime.UtcNow,
            UpdatedAt = DateTime.UtcNow
        };

        await _orm.Insert(link).ExecuteAffrowsAsync();
        _portalCache.InvalidateTenant(tenantContext.TenantId);
        return MapLink(link, category.Name);
    }

    public async Task<PortalLinkDto> UpdateAsync(Guid id, SavePortalLinkRequest request, TenantContext tenantContext)
    {
        var link = await _orm.Select<Bookmark>()
            .DisableGlobalFilter("TenantFilter")
            .Where(item => item.Id == id && item.TenantId == tenantContext.TenantId).ToOneAsync();
        if (link is null)
        {
            throw new KeyNotFoundException("链接不存在。");
        }

        var category = await _orm.Select<Folder>()
            .DisableGlobalFilter("TenantFilter")
            .Where(item => item.Id == request.CategoryId && item.TenantId == tenantContext.TenantId).ToOneAsync();
        if (category is null)
        {
            throw new InvalidOperationException("所属分类不存在。");
        }

        link.FolderId = request.CategoryId;
        link.Title = request.Title.Trim();
        link.Url = NormalizeHttpUrl(request.Url, "链接地址") ?? throw new InvalidOperationException("链接地址不能为空。");
        link.StandbyUrl = NormalizeHttpUrl(request.StandbyUrl, "备用地址");
        link.Description = string.IsNullOrWhiteSpace(request.Description) ? null : request.Description.Trim();
        link.Tags = string.IsNullOrWhiteSpace(request.Tags) ? null : request.Tags.Trim();
        link.IconUrl = string.IsNullOrWhiteSpace(request.IconUrl) ? null : request.IconUrl.Trim();
        link.FontIcon = string.IsNullOrWhiteSpace(request.FontIcon) ? null : request.FontIcon.Trim();
        link.IsPinned = request.IsPinned;
        link.SortOrder = request.SortOrder;
        link.UpdatedAt = DateTime.UtcNow;

        // 只更新表单字段，避免覆盖并发产生的点击数、检测状态等列。
        await _orm.Update<Bookmark>()
            .DisableGlobalFilter("TenantFilter")
            .Where(item => item.Id == id && item.TenantId == tenantContext.TenantId)
            .Set(item => item.FolderId, link.FolderId)
            .Set(item => item.Title, link.Title)
            .Set(item => item.Url, link.Url)
            .Set(item => item.StandbyUrl, link.StandbyUrl)
            .Set(item => item.Description, link.Description)
            .Set(item => item.Tags, link.Tags)
            .Set(item => item.IconUrl, link.IconUrl)
            .Set(item => item.FontIcon, link.FontIcon)
            .Set(item => item.IsPinned, link.IsPinned)
            .Set(item => item.SortOrder, link.SortOrder)
            .Set(item => item.UpdatedAt, link.UpdatedAt)
            .ExecuteAffrowsAsync();
        _portalCache.InvalidateTenant(tenantContext.TenantId);
        return MapLink(link, category.Name);
    }

    public async Task DeleteAsync(Guid id, TenantContext tenantContext)
    {
        var deleted = await _orm.Delete<Bookmark>()
            .DisableGlobalFilter("TenantFilter")
            .Where(item => item.Id == id && item.TenantId == tenantContext.TenantId).ExecuteAffrowsAsync();
        if (deleted == 0)
        {
            throw new KeyNotFoundException("链接不存在。");
        }
        _portalCache.InvalidateTenant(tenantContext.TenantId);
    }

    public async Task UpdateOrderAsync(IReadOnlyCollection<Guid> orderedIds, TenantContext tenantContext)
    {
        if (orderedIds.Count == 0)
        {
            return;
        }

        var ids = orderedIds.Distinct().ToList();
        var links = await _orm.Select<Bookmark>()
            .DisableGlobalFilter("TenantFilter")
            .Where(item => item.TenantId == tenantContext.TenantId && ids.Contains(item.Id)).ToListAsync();
        if (links.Count != ids.Count)
        {
            throw new InvalidOperationException("存在无效的链接排序数据。");
        }

        var categoryIds = links.Select(item => item.FolderId ?? Guid.Empty).Distinct().ToList();
        if (categoryIds.Count > 1)
        {
            throw new InvalidOperationException("只能对同一分类下的链接进行排序。");
        }

        var now = DateTime.UtcNow;
        var total = ids.Count;
        // 逐行只更新排序列，事务保证整体生效，不覆盖并发修改的标题、点击数等字段。
        _orm.Transaction(() =>
        {
            for (var index = 0; index < ids.Count; index++)
            {
                var linkId = ids[index];
                _orm.Update<Bookmark>()
                    .DisableGlobalFilter("TenantFilter")
                    .Where(item => item.Id == linkId && item.TenantId == tenantContext.TenantId)
                    .Set(item => item.SortOrder, (total - index) * 10)
                    .Set(item => item.UpdatedAt, now)
                    .ExecuteAffrows();
            }
        });
        _portalCache.InvalidateTenant(tenantContext.TenantId);
    }

    /// <summary>
    /// 去除首尾空白并校验地址仅使用 http/https 协议；空值返回 null。
    /// </summary>
    /// <param name="fieldName">用于错误提示的字段名称。</param>
    private static string? NormalizeHttpUrl(string? value, string fieldName)
    {
        if (string.IsNullOrWhiteSpace(value))
        {
            return null;
        }

        var trimmed = value.Trim();
        if (!Uri.TryCreate(trimmed, UriKind.Absolute, out var uri)
            || (uri.Scheme != Uri.UriSchemeHttp && uri.Scheme != Uri.UriSchemeHttps))
        {
            throw new InvalidOperationException($"{fieldName}仅支持 http 或 https 协议。");
        }

        return trimmed;
    }

    private static PortalLinkDto MapLink(Bookmark link, string categoryName)
    {
        return new PortalLinkDto
        {
            Id = link.Id,
            CategoryId = link.FolderId ?? Guid.Empty,
            CategoryName = categoryName,
            Title = link.Title,
            Url = link.Url,
            StandbyUrl = link.StandbyUrl,
            Description = link.Description,
            Tags = link.Tags,
            IconUrl = link.IconUrl,
            FontIcon = link.FontIcon,
            IsPinned = link.IsPinned,
            SortOrder = link.SortOrder,
            ClickCount = link.ClickCount,
            CheckStatus = link.CheckStatus,
            LastCheckedAt = link.LastCheckedAt,
            LastVisitedAt = link.LastVisitedAt
        };
    }
}
