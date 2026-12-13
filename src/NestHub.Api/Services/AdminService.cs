using System.Net;
using System.Text.RegularExpressions;
using FreeSql;
using NestHub.Api.Contracts.Admin;
using NestHub.Api.Domain.Entities;
using NestHub.Api.Infrastructure.MultiTenancy;

namespace NestHub.Api.Services;

public sealed class AdminService
{
    private readonly IFreeSql _orm;
    private readonly PortalCacheService _portalCache;

    public AdminService(IFreeSql orm, PortalCacheService portalCache)
    {
        _orm = orm;
        _portalCache = portalCache;
    }

    public async Task<IReadOnlyCollection<AdminCategoryItemDto>> GetCategoriesAsync(TenantContext tenantContext)
    {
        var categories = await _orm.Select<Folder>()
            .DisableGlobalFilter("TenantFilter")
            .Where(item => item.TenantId == tenantContext.TenantId)
            .OrderByDescending(item => item.SortOrder)
            .OrderBy(item => item.Name)
            .ToListAsync();

        var categoryMap = categories.ToDictionary(item => item.Id);
        var categoryIds = categories.Select(item => item.Id).ToList();
        var linkCounts = await _orm.Select<Bookmark>()
            .DisableGlobalFilter("TenantFilter")
            .Where(item => item.TenantId == tenantContext.TenantId && item.FolderId != null && categoryIds.Contains(item.FolderId.Value))
            .GroupBy(item => item.FolderId!.Value)
            .ToListAsync(item => new { FolderId = item.Key, Count = item.Count() });
        var linkCountMap = linkCounts.ToDictionary(item => item.FolderId, item => item.Count);

        // Build child folder lookup for parent link count aggregation
        var childFolderMap = categories
            .Where(c => c.ParentId.HasValue)
            .GroupBy(c => c.ParentId!.Value)
            .ToDictionary(g => g.Key, g => g.Select(c => c.Id).ToList());

        int GetLinkCount(Guid folderId)
        {
            var count = linkCountMap.GetValueOrDefault(folderId);
            if (childFolderMap.TryGetValue(folderId, out var childIds))
            {
                foreach (var childId in childIds)
                {
                    count += linkCountMap.GetValueOrDefault(childId);
                }
            }
            return count;
        }

        return categories.Select(item => new AdminCategoryItemDto
        {
            Id = item.Id,
            Name = item.Name,
            ParentId = item.ParentId,
            ParentName = item.ParentId.HasValue ? categoryMap.GetValueOrDefault(item.ParentId.Value)?.Name : null,
            Description = item.Description,
            Icon = item.Icon,
            SortOrder = item.SortOrder,
            LinkCount = GetLinkCount(item.Id),
            UpdatedAt = item.UpdatedAt
        }).ToList();
    }

    public async Task<IReadOnlyCollection<AdminLinkItemDto>> GetLinksAsync(TenantContext tenantContext, string? keyword = null, Guid? categoryId = null)
    {
        var categories = await _orm.Select<Folder>()
            .DisableGlobalFilter("TenantFilter")
            .Where(item => item.TenantId == tenantContext.TenantId)
            .ToListAsync();
        var categoryMap = categories.ToDictionary(item => item.Id, item => item.Name);
        var query = _orm.Select<Bookmark>()
            .DisableGlobalFilter("TenantFilter")
            .Where(item => item.TenantId == tenantContext.TenantId);

        if (categoryId.HasValue)
        {
            query = query.Where(item => item.FolderId == categoryId.Value);
        }

        if (!string.IsNullOrWhiteSpace(keyword))
        {
            keyword = keyword.Trim();
            query = query.Where(item =>
                item.Title.Contains(keyword) ||
                item.Url.Contains(keyword) ||
                (item.Description != null && item.Description.Contains(keyword)));
        }

        var links = await query
            .OrderByDescending(item => item.SortOrder)
            .OrderBy(item => item.Title)
            .ToListAsync();

        return links.Select(item => new AdminLinkItemDto
        {
            Id = item.Id,
            CategoryId = item.FolderId ?? Guid.Empty,
            CategoryName = item.FolderId.HasValue ? categoryMap.GetValueOrDefault(item.FolderId.Value, string.Empty) : string.Empty,
            Title = item.Title,
            Url = item.Url,
            StandbyUrl = item.StandbyUrl,
            Description = item.Description,
            Tags = item.Tags,
            IconUrl = item.IconUrl,
            FontIcon = item.FontIcon,
            IsPinned = item.IsPinned,
            SortOrder = item.SortOrder,
            ClickCount = item.ClickCount,
            UpdatedAt = item.UpdatedAt
        }).ToList();
    }

    public IReadOnlyCollection<AdminThemeOptionDto> GetThemes()
    {
        return
        [
            new AdminThemeOptionDto
            {
                Name = "default2",
                Title = "经典 · 简洁导航",
                Version = "1.5.0",
                Description = "高保真经典版：精细建筑网格底纹、悬浮圆角白侧栏、居中极简搜索与立体白色分类面板。",
                ScreenshotUrl = ""
            },
            new AdminThemeOptionDto
            {
                Name = "ocean",
                Title = "海洋 · 蔚蓝顶栏",
                Version = "1.5.0",
                Description = "蔚蓝透感粘性顶栏与胶囊分类筛选，海潮下划线标题与轻盈悬浮卡片，清爽开阔。",
                ScreenshotUrl = ""
            },
            new AdminThemeOptionDto
            {
                Name = "liquid",
                Title = "流光 · 液态玻璃",
                Version = "1.5.0",
                Description = "液态毛玻璃粘性顶栏与冰透悬浮卡片，柔和高光描边与极光流动氛围，清透灵动。",
                ScreenshotUrl = ""
            },
            new AdminThemeOptionDto
            {
                Name = "paper",
                Title = "纸笺 · 温润书卷",
                Version = "1.5.0",
                Description = "暖色宣纸顶栏流，衬线排版、双线书卷章节标题与棕金纸面卡片，温润雅致。",
                ScreenshotUrl = ""
            },
            new AdminThemeOptionDto
            {
                Name = "launchpad",
                Title = "起始页 · 沉浸桌面",
                Version = "1.5.0",
                Description = "沉浸式桌面起始页：大时钟问候、磨砂搜索栏、居中应用图标墙与底部悬浮毛玻璃 Dock。",
                ScreenshotUrl = ""
            },
            new AdminThemeOptionDto
            {
                Name = "sunset",
                Title = "晚霞 · 暮光桌面",
                Version = "1.5.0",
                Description = "暖杏暮霞渐变与柔光微尘，大时钟与磨砂图标展示区搭配底部悬浮 Dock，支持日暮双模式。",
                ScreenshotUrl = ""
            },
            new AdminThemeOptionDto
            {
                Name = "neon",
                Title = "霓虹 · 未来暗夜",
                Version = "1.5.0",
                Description = "暗夜赛博桌面起始页：荧光大时钟、霓虹描边应用图标与悬浮能量 Dock，未来感十足。",
                ScreenshotUrl = ""
            },
            new AdminThemeOptionDto
            {
                Name = "blackgold",
                Title = "曜金 · 黑金桌面",
                Version = "1.5.0",
                Description = "曜石黑与香槟金桌面起始页：衬线金辉时钟、精致细线图标墙与天鹅绒质感悬浮 Dock。",
                ScreenshotUrl = ""
            },
            new AdminThemeOptionDto
            {
                Name = "sakura",
                Title = "樱糖 · 二次元粉色",
                Version = "1.5.0",
                Description = "高保真樱糖原版：柔粉星芒侧栏、满屏落星夜空、奶油大圆角面板与轻盈糖果卡片，支持日夜双模式。",
                ScreenshotUrl = ""
            },
            new AdminThemeOptionDto
            {
                Name = "workspace",
                Title = "效率台 · 无框工作台",
                Version = "1.5.0",
                Description = "深石板靛蓝侧栏工作台，精炼搜索栏搭配卡片/磁贴/列表三视图切换与置顶快捷条。",
                ScreenshotUrl = ""
            },
            new AdminThemeOptionDto
            {
                Name = "directory",
                Title = "网址簿 · 极简目录",
                Version = "1.5.0",
                Description = "清爽蓝调无框目录工作台，锐利双色标题线与三视图切换，适合海量网址高效检索。",
                ScreenshotUrl = ""
            },
            new AdminThemeOptionDto
            {
                Name = "lime",
                Title = "青柠 · 清新效率台",
                Version = "1.5.0",
                Description = "深石墨绿侧栏衬托高对比青柠亮色高亮，支持卡片/磁贴/列表三视图切换与暗色模式。",
                ScreenshotUrl = ""
            }
        ];
    }

    public async Task<BackupExportDto> ExportAsync(TenantContext tenantContext)
    {
        var site = await _orm.Select<SiteSetting>()
            .DisableGlobalFilter("TenantFilter")
            .Where(item => item.TenantId == tenantContext.TenantId)
            .OrderByDescending(item => item.UpdatedAt)
            .OrderByDescending(item => item.CreatedAt)
            .ToOneAsync();
        var categories = await GetCategoriesAsync(tenantContext);
        var links = await GetLinksAsync(tenantContext);

        return new BackupExportDto
        {
            Site = new
            {
                site?.Title,
                site?.Subtitle,
                site?.Description,
                site?.LogoText,
                site?.LogoUrl,
                site?.SearchPlaceholder,
                site?.FooterText,
                site?.ThemeName,
                site?.MobileThemeName,
                site?.DefaultSearchEngine,
                site?.LogoMode,
                site?.ShowBottomDock
            },
            Categories = categories,
            Links = links
        };
    }

    public async Task<string> ExportBookmarkHtmlAsync(TenantContext tenantContext, BookmarkHtmlGenerator generator)
    {
        var tenant = await _orm.Select<Tenant>()
            .DisableGlobalFilter("TenantFilter")
            .Where(item => item.Id == tenantContext.TenantId).ToOneAsync();
        var folders = await _orm.Select<Folder>()
            .DisableGlobalFilter("TenantFilter")
            .Where(item => item.TenantId == tenantContext.TenantId)
            .ToListAsync();
        var links = await _orm.Select<Bookmark>()
            .DisableGlobalFilter("TenantFilter")
            .Where(item => item.TenantId == tenantContext.TenantId)
            .ToListAsync();

        return generator.GenerateHtml(tenant?.Name ?? "Bookmarks", folders, links);
    }

    public async Task<BookmarkImportResultDto> ImportBookmarksAsync(Guid? categoryId, Stream fileStream, TenantContext tenantContext)
    {
        if (categoryId.HasValue)
        {
            var categoryExists = await _orm.Select<Folder>()
                .DisableGlobalFilter("TenantFilter")
                .Where(item => item.Id == categoryId.Value && item.TenantId == tenantContext.TenantId)
                .AnyAsync();

            if (!categoryExists)
            {
                throw new InvalidOperationException("导入目标分类不存在。");
            }
        }

        using var reader = new StreamReader(fileStream);
        var content = await reader.ReadToEndAsync();

        return await ImportWithFoldersAsync(content, tenantContext, categoryId);
    }

    private async Task<BookmarkImportResultDto> ImportWithFoldersAsync(string content, TenantContext tenantContext, Guid? rootParentId = null)
    {
        var now = DateTime.UtcNow;
        var total = 0;
        var imported = 0;
        var failed = 0;

        var foldersToInsert = new List<Folder>();
        var linksToInsert = new List<Bookmark>();
        var seenUrls = new HashSet<string>();

        // Stack holds (Name, FolderId, ParentId) — FolderId is assigned immediately when <H3> is seen
        var folderStack = new List<(string Name, Guid FolderId, Guid? ParentId)>();
        var sortOrder = 0;

        var lines = content.Split('\n');
        foreach (var rawLine in lines)
        {
            var line = rawLine.Trim();

            var folderMatch = Regex.Match(line, @"<DT><H3[^>]*>(?<name>.*?)</H3>", RegexOptions.IgnoreCase);
            if (folderMatch.Success)
            {
                var name = WebUtility.HtmlDecode(folderMatch.Groups["name"].Value.Trim());
                if (!string.IsNullOrEmpty(name))
                {
                    var folderId = Guid.NewGuid();
                    var parentId = folderStack.Count > 0 ? (Guid?)folderStack[^1].FolderId : rootParentId;
                    folderStack.Add((name, folderId, parentId));
                    sortOrder += 10;

                    var iconMatch = Regex.Match(line, @"ICON=""(?<icon>[^""]+)""", RegexOptions.IgnoreCase);
                    var icon = iconMatch.Success ? WebUtility.HtmlDecode(iconMatch.Groups["icon"].Value.Trim()) : null;

                    foldersToInsert.Add(new Folder
                    {
                        Id = folderId,
                        TenantId = tenantContext.TenantId,
                        ParentId = parentId,
                        Name = name,
                        Icon = string.IsNullOrWhiteSpace(icon) ? null : icon,
                        SortOrder = sortOrder,
                        CreatedAt = now,
                        UpdatedAt = now
                    });
                }
                continue;
            }

            if (line.StartsWith("</DL>", StringComparison.OrdinalIgnoreCase))
            {
                if (folderStack.Count > 0)
                {
                    folderStack.RemoveAt(folderStack.Count - 1);
                }
                continue;
            }

            var linkMatch = Regex.Match(line, @"<A[^>]*HREF=""(?<url>[^""]+)""[^>]*>(?<title>.*?)</A>", RegexOptions.IgnoreCase);
            if (linkMatch.Success)
            {
                total++;
                var url = WebUtility.HtmlDecode(linkMatch.Groups["url"].Value.Trim());
                var title = WebUtility.HtmlDecode(Regex.Replace(linkMatch.Groups["title"].Value, "<.*?>", string.Empty).Trim());

                if (string.IsNullOrWhiteSpace(url) || string.IsNullOrWhiteSpace(title) || seenUrls.Contains(url))
                {
                    failed++;
                    continue;
                }

                Guid? folderId = rootParentId;
                if (folderStack.Count > 0)
                {
                    folderId = folderStack[^1].FolderId;
                }

                var linkIconMatch = Regex.Match(line, @"ICON=""(?<icon>[^""]+)""", RegexOptions.IgnoreCase);
                var linkIcon = linkIconMatch.Success ? WebUtility.HtmlDecode(linkIconMatch.Groups["icon"].Value.Trim()) : null;

                sortOrder += 10;
                linksToInsert.Add(new Bookmark
                {
                    Id = Guid.NewGuid(),
                    TenantId = tenantContext.TenantId,
                    FolderId = folderId,
                    Title = title,
                    Url = url,
                    IconUrl = linkIcon,
                    SortOrder = sortOrder,
                    CreatedAt = now,
                    UpdatedAt = now
                });
                seenUrls.Add(url);
                imported++;
            }
        }

        if (foldersToInsert.Count > 0)
        {
            // Reverse sort orders: HTML lists highest sortOrder first, but import assigns
            // increasing values, which would reverse the display order.
            var maxSort = foldersToInsert.Max(f => f.SortOrder) + 10;
            foreach (var f in foldersToInsert)
            {
                f.SortOrder = maxSort - f.SortOrder;
            }
        }

        if (linksToInsert.Count > 0)
        {
            // Reverse sort orders: same reason as folders
            var maxLinkSort = linksToInsert.Max(l => l.SortOrder) + 10;
            foreach (var l in linksToInsert)
            {
                l.SortOrder = maxLinkSort - l.SortOrder;
            }
        }

        if (foldersToInsert.Count > 0 || linksToInsert.Count > 0)
        {
            // 目录与书签在同一事务内写入，任一失败都整体回滚，避免残留孤立分类。
            _orm.Transaction(() =>
            {
                if (foldersToInsert.Count > 0)
                {
                    _orm.Insert<Folder>().AppendData(foldersToInsert).ExecuteAffrows();
                }

                if (linksToInsert.Count > 0)
                {
                    _orm.Insert<Bookmark>().AppendData(linksToInsert).ExecuteAffrows();
                }
            });
            _portalCache.InvalidateTenant(tenantContext.TenantId);
        }

        return new BookmarkImportResultDto
        {
            Total = total,
            Imported = imported,
            Failed = failed
        };
    }
}
