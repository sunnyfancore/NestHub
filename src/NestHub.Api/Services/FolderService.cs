using FreeSql;
using NestHub.Api.Contracts.Folders;
using NestHub.Api.Domain.Entities;
using NestHub.Api.Infrastructure.MultiTenancy;

namespace NestHub.Api.Services;

public sealed class FolderService
{
    private readonly IFreeSql _orm;
    private readonly PortalCacheService _portalCache;

    public FolderService(IFreeSql orm, PortalCacheService portalCache)
    {
        _orm = orm;
        _portalCache = portalCache;
    }

    public async Task<IReadOnlyCollection<FolderDto>> GetListAsync(TenantContext tenantContext)
    {
        var folders = await _orm.Select<Folder>()
            .Where(item => item.TenantId == tenantContext.TenantId)
            .OrderBy(item => item.SortOrder)
            .OrderBy(item => item.Name)
            .ToListAsync();

        var folderIds = folders.Select(item => item.Id).ToList();
        // 在数据库端分组计数，避免为统计数量加载全部书签实体。
        var bookmarkCounts = folderIds.Count == 0
            ? []
            : await _orm.Select<Bookmark>()
                .Where(item => item.TenantId == tenantContext.TenantId && item.FolderId != null && folderIds.Contains(item.FolderId.Value))
                .GroupBy(item => item.FolderId!.Value)
                .ToListAsync(group => new { FolderId = group.Key, Count = group.Count() });

        var bookmarkCountMap = bookmarkCounts.ToDictionary(item => item.FolderId, item => (int)item.Count);

        return folders.Select(item => new FolderDto
        {
            Id = item.Id,
            Name = item.Name,
            Description = item.Description,
            SortOrder = item.SortOrder,
            BookmarkCount = bookmarkCountMap.GetValueOrDefault(item.Id),
            CreatedAt = item.CreatedAt
        }).ToList();
    }

    public async Task<FolderDto> CreateAsync(SaveFolderRequest request, TenantContext tenantContext)
    {
        var existed = await _orm.Select<Folder>().Where(item => item.TenantId == tenantContext.TenantId && item.Name == request.Name.Trim()).AnyAsync();
        if (existed)
        {
            throw new InvalidOperationException("同一租户下已经存在同名目录。");
        }

        var folder = new Folder
        {
            Id = Guid.NewGuid(),
            TenantId = tenantContext.TenantId,
            Name = request.Name.Trim(),
            Description = string.IsNullOrWhiteSpace(request.Description) ? null : request.Description.Trim(),
            SortOrder = request.SortOrder,
            CreatedAt = DateTime.UtcNow,
            UpdatedAt = DateTime.UtcNow
        };

        await _orm.Insert(folder).ExecuteAffrowsAsync();
        _portalCache.InvalidateTenant(tenantContext.TenantId);

        return new FolderDto
        {
            Id = folder.Id,
            Name = folder.Name,
            Description = folder.Description,
            SortOrder = folder.SortOrder,
            BookmarkCount = 0,
            CreatedAt = folder.CreatedAt
        };
    }

    public async Task<FolderDto> UpdateAsync(Guid id, SaveFolderRequest request, TenantContext tenantContext)
    {
        var folder = await _orm.Select<Folder>().Where(item => item.Id == id && item.TenantId == tenantContext.TenantId).ToOneAsync();
        if (folder is null)
        {
            throw new KeyNotFoundException("目录不存在。");
        }

        var normalizedName = request.Name.Trim();
        var existed = await _orm.Select<Folder>()
            .Where(item => item.Id != id && item.Name == normalizedName)
            .Where(item => item.TenantId == tenantContext.TenantId)
            .AnyAsync();

        if (existed)
        {
            throw new InvalidOperationException("同一租户下已经存在同名目录。");
        }

        folder.Name = normalizedName;
        folder.Description = string.IsNullOrWhiteSpace(request.Description) ? null : request.Description.Trim();
        folder.SortOrder = request.SortOrder;
        folder.UpdatedAt = DateTime.UtcNow;

        await _orm.Update<Folder>()
            .Where(item => item.Id == id && item.TenantId == tenantContext.TenantId)
            .Set(item => item.Name, folder.Name)
            .Set(item => item.Description, folder.Description)
            .Set(item => item.SortOrder, folder.SortOrder)
            .Set(item => item.UpdatedAt, folder.UpdatedAt)
            .ExecuteAffrowsAsync();
        _portalCache.InvalidateTenant(tenantContext.TenantId);

        var bookmarkCount = await _orm.Select<Bookmark>().Where(item => item.TenantId == tenantContext.TenantId && item.FolderId == folder.Id).CountAsync();

        return new FolderDto
        {
            Id = folder.Id,
            Name = folder.Name,
            Description = folder.Description,
            SortOrder = folder.SortOrder,
            BookmarkCount = (int)bookmarkCount,
            CreatedAt = folder.CreatedAt
        };
    }

    public async Task DeleteAsync(Guid id, TenantContext tenantContext)
    {
        var folder = await _orm.Select<Folder>().Where(item => item.Id == id && item.TenantId == tenantContext.TenantId).ToOneAsync();
        if (folder is null)
        {
            throw new KeyNotFoundException("目录不存在。");
        }

        // 与分类删除规则保持一致：存在子目录时不允许删除。
        var hasChildren = await _orm.Select<Folder>().Where(item => item.TenantId == tenantContext.TenantId && item.ParentId == folder.Id).AnyAsync();
        if (hasChildren)
        {
            throw new InvalidOperationException("请先删除子目录。");
        }

        var bookmarkCount = await _orm.Select<Bookmark>().Where(item => item.TenantId == tenantContext.TenantId && item.FolderId == folder.Id).CountAsync();
        if (bookmarkCount > 0)
        {
            throw new InvalidOperationException("该目录下还有书签，请先转移或删除书签。");
        }

        await _orm.Delete<Folder>().Where(item => item.Id == id && item.TenantId == tenantContext.TenantId).ExecuteAffrowsAsync();
        _portalCache.InvalidateTenant(tenantContext.TenantId);
    }
}
