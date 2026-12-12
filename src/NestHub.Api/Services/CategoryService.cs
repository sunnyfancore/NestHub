using FreeSql;
using NestHub.Api.Contracts.Portal;
using NestHub.Api.Domain.Entities;
using NestHub.Api.Infrastructure.MultiTenancy;

namespace NestHub.Api.Services;

public sealed class CategoryService
{
    private readonly IFreeSql _orm;
    private readonly PortalCacheService _portalCache;

    public CategoryService(IFreeSql orm, PortalCacheService portalCache)
    {
        _orm = orm;
        _portalCache = portalCache;
    }

    public async Task<PortalCategoryDto> CreateAsync(SavePortalCategoryRequest request, TenantContext tenantContext)
    {
        var parent = await ValidateParentAsync(request.ParentId, null, tenantContext.TenantId);
        var normalizedName = request.Name.Trim();

        var exists = await _orm.Select<Folder>()
            .DisableGlobalFilter("TenantFilter")
            .Where(item => item.TenantId == tenantContext.TenantId && item.ParentId == request.ParentId && item.Name == normalizedName)
            .AnyAsync();

        if (exists)
        {
            throw new InvalidOperationException("同级分类中已存在相同名称。");
        }

        var category = new Folder
        {
            Id = Guid.NewGuid(),
            TenantId = tenantContext.TenantId,
            ParentId = request.ParentId,
            Name = normalizedName,
            Description = string.IsNullOrWhiteSpace(request.Description) ? null : request.Description.Trim(),
            Icon = string.IsNullOrWhiteSpace(request.Icon) ? null : request.Icon.Trim(),
            SortOrder = request.SortOrder,
            CreatedAt = DateTime.UtcNow,
            UpdatedAt = DateTime.UtcNow
        };

        await _orm.Insert(category).ExecuteAffrowsAsync();
        _portalCache.InvalidateTenant(tenantContext.TenantId);

        return MapCategory(category);
    }

    public async Task<PortalCategoryDto> UpdateAsync(Guid id, SavePortalCategoryRequest request, TenantContext tenantContext)
    {
        var category = await _orm.Select<Folder>()
            .DisableGlobalFilter("TenantFilter")
            .Where(item => item.Id == id && item.TenantId == tenantContext.TenantId).ToOneAsync();
        if (category is null)
        {
            throw new KeyNotFoundException("分类不存在。");
        }

        var parent = await ValidateParentAsync(request.ParentId, id, tenantContext.TenantId);
        if (request.ParentId.HasValue)
        {
            // 仅支持两级分类：已有子分类的分类挂到其他分类下会产生无法访问的三级分类。
            var hasChildren = await _orm.Select<Folder>()
                .DisableGlobalFilter("TenantFilter")
                .Where(item => item.TenantId == tenantContext.TenantId && item.ParentId == id)
                .AnyAsync();
            if (hasChildren)
            {
                throw new InvalidOperationException("该分类下还有子分类，不能设置父级分类。");
            }
        }

        var normalizedName = request.Name.Trim();
        var exists = await _orm.Select<Folder>()
            .DisableGlobalFilter("TenantFilter")
            .Where(item => item.TenantId == tenantContext.TenantId && item.Id != id && item.ParentId == request.ParentId && item.Name == normalizedName)
            .AnyAsync();

        if (exists)
        {
            throw new InvalidOperationException("同级分类中已存在相同名称。");
        }

        category.Name = normalizedName;
        category.ParentId = request.ParentId;
        category.Description = string.IsNullOrWhiteSpace(request.Description) ? null : request.Description.Trim();
        category.Icon = string.IsNullOrWhiteSpace(request.Icon) ? null : request.Icon.Trim();
        category.SortOrder = request.SortOrder;
        category.UpdatedAt = DateTime.UtcNow;

        await _orm.Update<Folder>()
            .DisableGlobalFilter("TenantFilter")
            .Where(item => item.Id == id && item.TenantId == tenantContext.TenantId)
            .Set(item => item.Name, category.Name)
            .Set(item => item.ParentId, category.ParentId)
            .Set(item => item.Description, category.Description)
            .Set(item => item.Icon, category.Icon)
            .Set(item => item.SortOrder, category.SortOrder)
            .Set(item => item.UpdatedAt, category.UpdatedAt)
            .ExecuteAffrowsAsync();
        _portalCache.InvalidateTenant(tenantContext.TenantId);
        return MapCategory(category);
    }

    public async Task DeleteAsync(Guid id, TenantContext tenantContext)
    {
        var category = await _orm.Select<Folder>()
            .DisableGlobalFilter("TenantFilter")
            .Where(item => item.Id == id && item.TenantId == tenantContext.TenantId).ToOneAsync();
        if (category is null)
        {
            throw new KeyNotFoundException("分类不存在。");
        }

        var childCount = await _orm.Select<Folder>()
            .DisableGlobalFilter("TenantFilter")
            .Where(item => item.TenantId == tenantContext.TenantId && item.ParentId == id).CountAsync();
        if (childCount > 0)
        {
            throw new InvalidOperationException("请先删除子分类。");
        }

        var linkCount = await _orm.Select<Bookmark>()
            .DisableGlobalFilter("TenantFilter")
            .Where(item => item.TenantId == tenantContext.TenantId && item.FolderId == id).CountAsync();
        if (linkCount > 0)
        {
            throw new InvalidOperationException("请先删除或迁移该分类下的链接。");
        }

        await _orm.Delete<Folder>().DisableGlobalFilter("TenantFilter").Where(item => item.Id == id && item.TenantId == tenantContext.TenantId).ExecuteAffrowsAsync();
        _portalCache.InvalidateTenant(tenantContext.TenantId);
    }

    public async Task UpdateOrderAsync(IReadOnlyCollection<Guid> orderedIds, TenantContext tenantContext)
    {
        if (orderedIds.Count == 0)
        {
            return;
        }

        var ids = orderedIds.Distinct().ToList();
        var categories = await _orm.Select<Folder>()
            .DisableGlobalFilter("TenantFilter")
            .Where(item => item.TenantId == tenantContext.TenantId && ids.Contains(item.Id)).ToListAsync();
        if (categories.Count != ids.Count)
        {
            throw new InvalidOperationException("存在无效的分类排序数据。");
        }

        var parentIds = categories.Select(item => item.ParentId ?? Guid.Empty).Distinct().ToList();
        if (parentIds.Count > 1)
        {
            throw new InvalidOperationException("只能对同级分类进行排序。");
        }

        var now = DateTime.UtcNow;
        var total = ids.Count;
        // 逐行只更新排序列，事务保证整体生效，不覆盖并发修改的名称、图标等字段。
        _orm.Transaction(() =>
        {
            for (var index = 0; index < ids.Count; index++)
            {
                var categoryId = ids[index];
                _orm.Update<Folder>()
                    .DisableGlobalFilter("TenantFilter")
                    .Where(item => item.Id == categoryId && item.TenantId == tenantContext.TenantId)
                    .Set(item => item.SortOrder, (total - index) * 10)
                    .Set(item => item.UpdatedAt, now)
                    .ExecuteAffrows();
            }
        });
        _portalCache.InvalidateTenant(tenantContext.TenantId);
    }

    private async Task<Folder?> ValidateParentAsync(Guid? parentId, Guid? selfId, Guid tenantId)
    {
        if (!parentId.HasValue)
        {
            return null;
        }

        if (selfId.HasValue && parentId.Value == selfId.Value)
        {
            throw new InvalidOperationException("分类不能设置自己为父级。");
        }

        var parent = await _orm.Select<Folder>()
            .DisableGlobalFilter("TenantFilter")
            .Where(item => item.Id == parentId.Value && item.TenantId == tenantId).ToOneAsync();
        if (parent is null)
        {
            throw new InvalidOperationException("父级分类不存在。");
        }

        if (parent.ParentId.HasValue)
        {
            throw new InvalidOperationException("仅允许选择顶级分类作为父级。");
        }

        return parent;
    }

    private static PortalCategoryDto MapCategory(Folder category)
    {
        return new PortalCategoryDto
        {
            Id = category.Id,
            ParentId = category.ParentId,
            Name = category.Name,
            Description = category.Description,
            Icon = category.Icon,
            SortOrder = category.SortOrder
        };
    }
}
