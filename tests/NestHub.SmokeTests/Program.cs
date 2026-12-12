using System.IdentityModel.Tokens.Jwt;
using System.Net;
using System.Security.Claims;
using System.Security.Cryptography;
using System.Text;
using Microsoft.AspNetCore.Identity;
using Microsoft.Extensions.Logging.Abstractions;
using NestHub.Api.Infrastructure.Configuration;
using NestHub.Api.Infrastructure.Security;
using System.Text.Json;
using System.Text.Json.Nodes;
using Microsoft.AspNetCore.Http;
using Microsoft.AspNetCore.Mvc;
using Microsoft.Extensions.Caching.Memory;
using Microsoft.Extensions.Options;
using NestHub.Api.Contracts.Portal;
using NestHub.Api.Controllers;
using Microsoft.Extensions.Configuration;
using FreeSql;
using Microsoft.Data.Sqlite;
using NestHub.Api.Domain.Entities;
using NestHub.Api.Services;
using NestHub.Api.Infrastructure.MultiTenancy;

static void Check(bool condition, string message) { if (!condition) throw new Exception(message); }

var icons = SiteIconService.ParseIcons("""
    <base href='/app/'>
    <link HREF='images/apple.png' REL='apple-touch-icon'>
    <link href="/api/branding/icon?v=1&amp;size=32" rel='shortcut icon'>
    <link rel='icon' href='data:image/svg+xml,ignored'>
    <link rel='icon' href='https://user:password@example.com/private.png'>
    """, new Uri("https://example.com/dashboard"));
Check(icons.SequenceEqual(new[] { "https://example.com/api/branding/icon?v=1&size=32", "https://example.com/app/images/apple.png" }), "Icon declaration parsing failed");
foreach (var ip in new[] { "127.0.0.1", "10.0.0.2", "172.31.1.1", "192.168.1.1", "169.254.169.254", "100.64.0.1", "::1", "fc00::1", "fe80::1", "::ffff:192.168.1.1" })
    Check(!SiteIconService.IsPublicAddress(IPAddress.Parse(ip)), "Private address allowed: " + ip);
foreach (var ip in new[] { "8.8.8.8", "1.1.1.1", "2606:4700:4700::1111" })
    Check(SiteIconService.IsPublicAddress(IPAddress.Parse(ip)), "Public address rejected: " + ip);
using (var discovery = new SiteIconService())
{
    Check(await discovery.LoadImageAsync("http://127.0.0.1/favicon.ico", CancellationToken.None) is null, "Loopback image proxy allowed");
    Check(await discovery.LoadImageAsync("https://user:password@example.com/favicon.ico", CancellationToken.None) is null, "Image proxy accepted embedded credentials");
    Check((await discovery.DiscoverAsync("http://127.0.0.1/favicon", CancellationToken.None)).Count == 0, "Loopback discovery allowed");
}
Console.WriteLine("ICON_DECLARATIONS_AND_NETWORK_GUARDS_OK");

var directory = Path.Combine(Path.GetTempPath(), "nesthub-test-" + Guid.NewGuid().ToString("N"));
Directory.CreateDirectory(directory);
try
{
    var sourceString = new SqliteConnectionStringBuilder { DataSource = Path.Combine(directory, "source.db"), Pooling = false }.ConnectionString;
    var targetString = new SqliteConnectionStringBuilder { DataSource = Path.Combine(directory, "target.db"), Pooling = false }.ConnectionString;
    using var source = new FreeSqlBuilder().UseConnectionString(DataType.Sqlite, sourceString).Build();
    using var target = new FreeSqlBuilder().UseConnectionString(DataType.Sqlite, targetString).Build();
    DatabaseMigrationService.CreateSchema(source);
    DatabaseMigrationService.CreateSchema(target);
    Check(target.Ado.Query<string>("SELECT dflt_value FROM pragma_table_info('tenants') WHERE name = 'token_version'").Single() == "0",
        "Session version default missing");
    using (var reopened = new FreeSqlBuilder().UseConnectionString(DataType.Sqlite, targetString).Build())
        Check(string.IsNullOrWhiteSpace(reopened.CodeFirst.GetComparisonDDLStatements<Tenant>()),
            "Tenant schema would be recreated on restart");
    var id = Guid.NewGuid(); var folder = Guid.NewGuid(); var bookmark = Guid.NewGuid();
    var now = new DateTime(2026, 10, 10, 10, 20, 30, 123).AddTicks(4560);
    await source.Insert(new Tenant { Id = id, Name = "迁移租户", Email = "test@example.com", PasswordHash = "original-password-hash", IsSuperAdmin = true, CreatedAt = now, UpdatedAt = now }).ExecuteAffrowsAsync();
    await source.Insert(new SiteSetting { Id = Guid.NewGuid(), TenantId = id, Title = "原导航", ThemeName = "liquid", CreatedAt = now, UpdatedAt = now }).ExecuteAffrowsAsync();
    using var memory = new MemoryCache(new MemoryCacheOptions());
    var cache = new PortalCacheService(memory, Options.Create(new JsonOptions()));
    var siteService = new SiteSettingService(source, cache);
    await siteService.UpdateThemeAsync("blackgold", new TenantContext(id, id, "迁移租户", "test@example.com", "迁移租户"));
    var themeSetting = await source.Select<SiteSetting>().Where(item => item.TenantId == id).ToOneAsync();
    Check(themeSetting.Title == "原导航" && themeSetting.ThemeName == "blackgold" && themeSetting.MobileThemeName == "blackgold", "Theme-only update lost settings or mobile theme");
    await source.Insert(new Folder { Id = folder, TenantId = id, Name = "中文分类", CreatedAt = now, UpdatedAt = now }).ExecuteAffrowsAsync();
    await source.Insert(new Bookmark { Id = bookmark, TenantId = id, FolderId = folder, Title = "自建站", Url = "https://example.com", IconUrl = "https://example.com/api/branding/icon", CreatedAt = now, UpdatedAt = now, IsPinned = true, ClickCount = 17 }).ExecuteAffrowsAsync();
    await source.Insert(new ShareLink { Id = Guid.NewGuid(), TenantId = id, CreatedAt = now, UpdatedAt = now }).ExecuteAffrowsAsync();
    await source.Insert(new TransitionSetting { Id = Guid.NewGuid(), TenantId = id, AdScript1 = "测试脚本", CreatedAt = now, UpdatedAt = now }).ExecuteAffrowsAsync();
    await source.Insert(new SmtpSetting { Id = Guid.NewGuid(), Host = "mail.example.com", Username = "test", Password = "smtp-secret", CreatedAt = now, UpdatedAt = now }).ExecuteAffrowsAsync();
    await source.Insert(new PasswordResetToken { Id = Guid.NewGuid(), UserId = id, Token = "reset-token", CreatedAt = now, ExpiresAt = now.AddHours(1) }).ExecuteAffrowsAsync();
    await using var input = new SqliteConnection(sourceString); await input.OpenAsync();
    await using var output = new SqliteConnection(targetString); await output.OpenAsync();
    await using var read = await input.BeginTransactionAsync();
    await using var write = await output.BeginTransactionAsync();
    await DatabaseMigrationService.CopyAllAsync(source, target, read, write);
    await write.CommitAsync(); await read.CommitAsync();
    Check((await target.Select<Tenant>().FirstAsync()).PasswordHash == "original-password-hash", "Password hash changed");
    Check((await target.Select<Bookmark>().FirstAsync()).ClickCount == 17, "Bookmark state changed");
    Console.WriteLine("SQLITE_EIGHT_TABLES_FULL_FIELD_COPY_OK");
    var portalService = new PortalService(target, cache);
    var viewer = new TenantContext(id, id, "用户", "test@example.com", "迁移租户");
    var otherId = Guid.NewGuid();
    foreach (var denied in new TenantContext?[] { null, viewer with { TenantId = otherId, UserId = otherId } })
    {
        try { await portalService.RecordClickAsync(bookmark, denied); throw new Exception("Private click accepted"); }
        catch (KeyNotFoundException) { }
    }
    Check((await portalService.SearchAsync("自建", viewer)).Single().CategoryName == "中文分类" &&
        (await portalService.SearchAsync("自建", null)).Count == 0, "Search returned incorrect tenant or category");
    await Task.WhenAll(Enumerable.Range(0, 20).Select(_ => Task.Run(() => portalService.RecordClickAsync(bookmark, viewer))));
    var clicked = await target.Select<Bookmark>().Where(item => item.Id == bookmark).FirstAsync();
    Check(clicked.ClickCount == 37 && clicked.Title == "自建站", "Concurrent clicks lost counts or changed bookmark content");
    try { await portalService.RecordClickAsync(Guid.NewGuid(), null); throw new Exception("Missing link accepted"); } catch (KeyNotFoundException) { }
    var sessions = new TenantSessionCache(target, memory);
    var superAdmin = new SuperAdminService(target, new Microsoft.AspNetCore.Identity.PasswordHasher<Tenant>(), cache, sessions);
    var tenantSummary = await superAdmin.GetTenantsAsync();
    Check(tenantSummary.Single(item => item.Id == id).LinkCount == 1, "Database grouped tenant counts incorrect");
    Console.WriteLine("ATOMIC_CONCURRENT_CLICKS_AND_DATABASE_GROUPED_COUNTS_OK");
    await CheckPortalAsync(target, cache, portalService, superAdmin, id);
    await CheckAuthAsync(target, sessions, superAdmin);
}
finally { Directory.Delete(directory, recursive: true); }

using var disabledUpdates = new SystemUpdateService(new ConfigurationBuilder().AddInMemoryCollection().Build());
Check(!disabledUpdates.Enabled, "Disabled updates allowed");
using var legacyUpdates = new SystemUpdateService(new ConfigurationBuilder().AddInMemoryCollection(new Dictionary<string,string?> { ["Updates:Enabled"] = "true" }).Build());
Check(!legacyUpdates.Enabled && legacyUpdates.DisabledReason!.Contains("启动器"), "Legacy image accepted updates");
var accessor = new TenantContextAccessor();
var controller = new NestHub.Api.Controllers.SystemUpdatesController(disabledUpdates, accessor);
Check(await controller.Apply(CancellationToken.None) is Microsoft.AspNetCore.Mvc.ForbidResult, "Anonymous update allowed");
accessor.Set(new(Guid.NewGuid(), Guid.NewGuid(), "user", "user@example.com", "tenant"));
Check(await controller.Apply(CancellationToken.None) is Microsoft.AspNetCore.Mvc.ForbidResult, "Tenant update allowed");
Check(controller.Network() is Microsoft.AspNetCore.Mvc.ForbidResult, "Tenant read update network settings");
Check(await controller.SaveNetwork(new(), CancellationToken.None) is Microsoft.AspNetCore.Mvc.ForbidResult, "Tenant changed update network settings");
Check(await controller.TestNetwork(new(), CancellationToken.None) is Microsoft.AspNetCore.Mvc.ForbidResult, "Tenant tested update network settings");
foreach (var url in new[] { "http://github.com/sunnyfancore/NestHub/releases/download/a/a.zip", "https://evil.example/a.zip", "https://github.com/other/repo/releases/download/a/a.zip" })
{
    try { SystemUpdateService.ValidateUrl(url); throw new Exception("Untrusted URL allowed"); } catch (InvalidDataException) { }
}
SystemUpdateService.ValidateUrl("https://github.com/sunnyfancore/NestHub/releases/download/app-test/app.zip");
var updateDirectory = Path.Combine(Path.GetTempPath(), "nesthub-package-" + Guid.NewGuid().ToString("N"));
Directory.CreateDirectory(updateDirectory);
try
{
    foreach (var entry in new[] { "../escape", "AppData/nesthub.db", "C:/escape", "/escape" })
    {
        var zipPath = Path.Combine(updateDirectory, "test.zip");
        using (var zip = System.IO.Compression.ZipFile.Open(zipPath, System.IO.Compression.ZipArchiveMode.Create)) zip.CreateEntry(entry);
        try { SystemUpdateService.ExtractPackage(zipPath, Path.Combine(updateDirectory, "output")); throw new Exception("Unsafe archive allowed"); } catch (InvalidDataException) { }
        File.Delete(zipPath);
    }
    var good = Path.Combine(updateDirectory, "good.zip");
    using (var zip = System.IO.Compression.ZipFile.Open(good, System.IO.Compression.ZipArchiveMode.Create))
        foreach (var entry in new[] { "NestHub.Api.dll", "NestHub.Api.runtimeconfig.json", "wwwroot/index.html" }) zip.CreateEntry(entry);
    SystemUpdateService.ExtractPackage(good, Path.Combine(updateDirectory, "valid"));
    Check(File.Exists(Path.Combine(updateDirectory, "valid", "wwwroot/index.html")), "Valid package not extracted");
}
finally { Directory.Delete(updateDirectory, true); }
Console.WriteLine("APPLICATION_UPDATE_AUTHORIZATION_AND_ARCHIVE_GUARDS_OK");

var manifest = JsonNode.Parse("""{"revision":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","runtime":"net10.0","packages":{"linux-x64":{"url":"https://github.com/sunnyfancore/NestHub/releases/download/app-test/app.zip","size":10,"sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}}}""")!.AsObject();
SystemUpdateService.ValidateManifest(manifest, "linux-x64");
foreach (var mode in new[] { "runtime", "hash", "size", "revision", "url", "sha256", "missing-size", "packages" })
{
    var invalid = (JsonObject)manifest.DeepClone();
    if (mode is "url" or "sha256") invalid["packages"]!["linux-x64"]![mode] = null;
    if (mode == "missing-size") invalid["packages"]!["linux-x64"]!.AsObject().Remove("size");
    if (mode == "packages") invalid["packages"] = null;
    if (mode == "runtime") invalid["runtime"] = "net11.0";
    if (mode == "revision") invalid["revision"] = "../escape";
    if (mode == "hash") invalid["packages"]!["linux-x64"]!["sha256"] = "bad";
    if (mode == "size") invalid["packages"]!["linux-x64"]!["size"] = 99999999999L;
    try { SystemUpdateService.ValidateManifest(invalid, "linux-x64"); throw new Exception("Invalid manifest allowed: " + mode); } catch (InvalidDataException) { }
}
Console.WriteLine("APPLICATION_MANIFEST_RUNTIME_AND_SIZE_CHECKS_OK");

using (var handler = new ApplicationPackageHandler(false))
using (var cacheService = new SystemUpdateService(new ConfigurationBuilder().AddInMemoryCollection(new Dictionary<string,string?> { ["NESTHUB_BUILD_REVISION"] = new string('a',40) }).Build(), client: new HttpClient(handler)))
{
    var adminContext = new TenantContextAccessor();
    adminContext.Set(new(Guid.NewGuid(), Guid.NewGuid(), "admin", "admin@example.com", "tenant", true));
    handler.NullManifest = true;
    var updateController = new SystemUpdatesController(cacheService, adminContext);
    Check(await updateController.Check(CancellationToken.None) is ObjectResult { StatusCode: 502 }, "Null manifest was not rejected cleanly");
    handler.NullManifest = false;
    Check((await cacheService.CheckAsync(CancellationToken.None)).HasUpdate, "Initial release missing");
    handler.FailQueries = true;
    try { await cacheService.CheckAsync(CancellationToken.None, true); throw new Exception("Failed query unexpectedly succeeded"); }
    catch (HttpRequestException) { }
    Check((await cacheService.CheckAsync(CancellationToken.None)).HasUpdate, "Failed refresh discarded verified release");
}
Console.WriteLine("APPLICATION_RELEASE_CACHE_SURVIVES_NETWORK_FAILURE_OK");
var unorderedReleases = JsonNode.Parse("""[{"draft":false,"tag_name":"app-old","published_at":"2026-10-11T07:01:49Z"},{"draft":false,"tag_name":"app-new","published_at":"2026-10-11T07:22:45Z"},{"draft":true,"tag_name":"app-draft","published_at":"2026-10-12T00:00:00Z"}]""")!.AsArray();
Check(SystemUpdateService.OrderedApplicationReleases(unorderedReleases).First()!["tag_name"]!.GetValue<string>() == "app-new", "Release API ordering hid newer application package");
Console.WriteLine("APPLICATION_RELEASE_PUBLICATION_ORDER_OK");

var networkRoot = Path.Combine(Path.GetTempPath(), "nesthub-network-" + Guid.NewGuid().ToString("N"));
var networkConfig = new ConfigurationBuilder().AddInMemoryCollection(new Dictionary<string,string?> { ["Updates:DataPath"] = networkRoot, ["Updates:ProxyUrl"] = "http://192.168.1.2:7890" }).Build();
try
{
    using (var service = new SystemUpdateService(networkConfig))
    {
        Check(service.GetNetworkSettings().ProxyUrl == "http://192.168.1.2:7890", "Environment proxy fallback lost");
        networkConfig["Updates:ProxyUrl"] = "file:///invalid";
        try { service.GetNetworkSettings(); throw new Exception("Invalid environment proxy accepted"); }
        catch (InvalidOperationException) { }
        networkConfig["Updates:ProxyUrl"] = "http://192.168.1.2:7890";
        await service.SaveNetworkSettingsAsync(new("", "https://ghfast.top/"), CancellationToken.None);
        Check(service.GetNetworkSettings() == new SystemUpdateService.NetworkSettings("", "https://ghfast.top"), "Network settings not normalized");
        foreach (var invalid in new[] { new SystemUpdateService.NetworkSettings("file:///tmp/test"), new SystemUpdateService.NetworkSettings("http://user:password@host"), new SystemUpdateService.NetworkSettings("", "http://mirror.test"), new SystemUpdateService.NetworkSettings("", "https://mirror.test/?secret=abc") })
        {
            try { await service.SaveNetworkSettingsAsync(invalid, CancellationToken.None); throw new Exception("Invalid network configuration accepted"); }
            catch (InvalidOperationException) { }
        }
    }
    using var restored = new SystemUpdateService(networkConfig);
    Check(restored.GetNetworkSettings().MirrorUrl == "https://ghfast.top" && restored.GetNetworkSettings().ProxyUrl == "", "Saved settings did not survive restart or override environment");
    await File.WriteAllTextAsync(Path.Combine(restored.Root, "network.json"), """{"ProxyUrl":"file:///invalid"}""");
    try { restored.GetNetworkSettings(); throw new Exception("Invalid stored proxy accepted"); }
    catch (InvalidOperationException) { }
    await restored.SaveNetworkSettingsAsync(new(), CancellationToken.None);
    Check(restored.GetNetworkSettings() == new SystemUpdateService.NetworkSettings(), "Explicit direct mode did not override environment proxy");
}
finally { if (Directory.Exists(networkRoot)) Directory.Delete(networkRoot, true); }
Console.WriteLine("APPLICATION_NETWORK_SETTINGS_PERSISTENCE_VALIDATION_AND_DIRECT_OVERRIDE_OK");

if (OperatingSystem.IsLinux())
{
    foreach (var corrupt in new[] { true, false })
    {
        var root = Path.Combine(Path.GetTempPath(), "nesthub-install-" + Guid.NewGuid().ToString("N"));
        var lifetime = new UpdateTestLifetime();
        var config = new ConfigurationBuilder().AddInMemoryCollection(new Dictionary<string,string?> { ["Updates:Enabled"] = "true", ["Updates:DataPath"] = root, ["NESTHUB_APP_LAUNCHER"] = "1", ["NESTHUB_BUILD_REVISION"] = new string('a',40) }).Build();
        using var handler = new ApplicationPackageHandler(corrupt);
        using var service = new SystemUpdateService(config, lifetime, new HttpClient(handler));
        try
        {
            Check((await service.CheckAsync(CancellationToken.None)).HasUpdate, "Application release not detected");
            handler.FailQueries = true;
            await service.ApplyAsync(CancellationToken.None);
            try { await service.ApplyAsync(CancellationToken.None); throw new Exception("Duplicate application update accepted"); } catch (InvalidOperationException) { }
            for (var i = 0; i < 100 && service.Progress().UpdateState is not ("failed" or "checking"); i++) await Task.Delay(100);
            if (corrupt)
            {
                Check(service.Progress().UpdateState == "failed", "Corrupt package not rejected");
                Check(!File.Exists(Path.Combine(root,"updates","pending.json")) && !lifetime.Stopped, "Corrupt package activated");
            }
            else
            {
                for (var i = 0; i < 30 && !lifetime.Stopped; i++) await Task.Delay(100);
                Check(lifetime.Stopped && File.Exists(Path.Combine(root,"updates","pending.json")), "Valid package not scheduled for restart");
                Check(Directory.Exists(Path.Combine(root,"updates","releases",new string('b',40),"AppData")), "Persistent data not linked");
            }
        }
        finally { if (Directory.Exists(root)) Directory.Delete(root, true); }
    }
    Console.WriteLine("APPLICATION_DOWNLOAD_CHECKSUM_ACTIVATION_AND_DUPLICATE_GUARDS_OK");
}

// Real SQLite share isolation, hashing, legacy migration, expiry and revocation checks.
var shareDirectory = Path.Combine(Path.GetTempPath(), "nesthub-shares-" + Guid.NewGuid().ToString("N"));
Directory.CreateDirectory(shareDirectory);
try
{
    using var orm = new FreeSqlBuilder().UseConnectionString(DataType.Sqlite,
        new SqliteConnectionStringBuilder { DataSource = Path.Combine(shareDirectory, "shares.db"), Pooling = false }.ConnectionString).Build();
    DatabaseMigrationService.CreateSchema(orm);
    var owner = Guid.NewGuid(); var other = Guid.NewGuid(); var root = Guid.NewGuid(); var child = Guid.NewGuid(); var sibling = Guid.NewGuid(); var foreign = Guid.NewGuid();
    await orm.Insert(new[] { new Tenant { Id = owner, Name = "Owner" }, new Tenant { Id = other, Name = "Other" } }).ExecuteAffrowsAsync();
    await orm.Insert(new[] {
        new Folder { Id = root, TenantId = owner, Name = "Shared" }, new Folder { Id = child, TenantId = owner, ParentId = root, Name = "Child" },
        new Folder { Id = sibling, TenantId = owner, Name = "Private" }, new Folder { Id = foreign, TenantId = other, ParentId = root, Name = "Foreign" }
    }).ExecuteAffrowsAsync();
    await orm.Insert(new[] {
        new Bookmark { Id = Guid.NewGuid(), TenantId = owner, FolderId = root, Title = "Root", Url = "https://example.com" },
        new Bookmark { Id = Guid.NewGuid(), TenantId = owner, FolderId = child, Title = "Child", Url = "http://example.com" },
        new Bookmark { Id = Guid.NewGuid(), TenantId = owner, FolderId = sibling, Title = "Private", Url = "https://example.com" },
        new Bookmark { Id = Guid.NewGuid(), TenantId = other, FolderId = foreign, Title = "Foreign", Url = "https://example.com" },
        new Bookmark { Id = Guid.NewGuid(), TenantId = other, FolderId = root, Title = "WrongTenant", Url = "https://example.com" },
        new Bookmark { Id = Guid.NewGuid(), TenantId = owner, FolderId = root, Title = "Unsafe", Url = "javascript:alert(1)" },
        new Bookmark { Id = Guid.NewGuid(), TenantId = owner, FolderId = root, Title = "Credentials", Url = "https://user:pass@example.com" }
    }).ExecuteAffrowsAsync();
    var service = new ShareService(orm); var context = new TenantContext(owner, owner, "Owner", "owner@example.com", "Owner");
    var outsider = new TenantContext(other, other, "Other", "other@example.com", "Other");
    var created = await service.CreateAsync(new() { CategoryId = root, Password = "share-test-password", Note = "private note" }, context);
    Check(created.ShareCode.Length == 64 && created.HasPassword && created.ExpireAt > DateTime.UtcNow.AddDays(6), "Secure token/default expiry missing");
    var stored = await orm.Select<ShareLink>().Where(x => x.Id == created.Id).ToOneAsync();
    Check(stored.Password is null && stored.PasswordHash is not null && stored.PasswordHash != "share-test-password", "Share password not hashed");
    var wrongPasswordRejected = false;
    try { await service.ReadAsync(created.ShareCode, "wrong"); } catch (UnauthorizedAccessException) { wrongPasswordRejected = true; }
    Check(wrongPasswordRejected, "Wrong share password accepted");
    var content = await service.ReadAsync(created.ShareCode, "share-test-password");
    Check(content.Categories.SelectMany(x => x.Links).Select(x => x.Title).Order().SequenceEqual(new[] { "Child", "Root" }), "Share leaked sibling/tenant/unsafe bookmark");
    Check(!System.Text.Json.JsonSerializer.Serialize(content).Contains("private note"), "Private share note leaked");
    Check(!System.Text.Json.JsonSerializer.Serialize(await service.GetListAsync(context)).Contains("share-test-password"), "Share list exposes password");
    var forbiddenCreate = false; try { await service.CreateAsync(new() { CategoryId = root }, outsider); } catch (InvalidOperationException) { forbiddenCreate = true; }
    Check(forbiddenCreate, "Cross-tenant share creation accepted");
    var forbiddenDelete = false; try { await service.DeleteAsync(created.Id, outsider); } catch (KeyNotFoundException) { forbiddenDelete = true; }
    Check(forbiddenDelete && (await service.GetListAsync(outsider)).Count == 0, "Cross-tenant share listing/deletion allowed");
    await orm.Update<Tenant>().Where(x => x.Id == owner).Set(x => x.IsActive, false).ExecuteAffrowsAsync();
    var disabled = false; try { await service.GetPublicInfoAsync(created.ShareCode); } catch (KeyNotFoundException) { disabled = true; }
    Check(disabled, "Disabled tenant's share remains accessible");
    await orm.Update<Tenant>().Where(x => x.Id == owner).Set(x => x.IsActive, true).ExecuteAffrowsAsync();
    await orm.Update<ShareLink>().Where(x => x.Id == created.Id).Set(x => x.ExpireAt, DateTime.UtcNow.AddMinutes(-1)).ExecuteAffrowsAsync();
    var expired = false; try { await service.ReadAsync(created.ShareCode, "share-test-password"); } catch (KeyNotFoundException) { expired = true; }
    Check(expired, "Expired share readable");
    var publicShare = await service.CreateAsync(new() { CategoryId = child, NeverExpires = true }, context);
    Check(!publicShare.HasPassword && publicShare.ExpireAt is null && (await service.ReadAsync(publicShare.ShareCode, null)).Categories.Count == 1, "Public child share scope wrong");
    await service.DeleteAsync(publicShare.Id, context);
    var revoked = false; try { await service.GetPublicInfoAsync(publicShare.ShareCode); } catch (KeyNotFoundException) { revoked = true; }
    Check(revoked, "Revoked share readable");
    var legacy = new ShareLink { Id = Guid.NewGuid(), TenantId = owner, CategoryId = child, ShareCode = "deadbeef", Password = "legacy-password" };
    await orm.Insert(legacy).ExecuteAffrowsAsync(); await service.UpgradeLegacyAsync(); await service.UpgradeLegacyAsync();
    var migrated = await orm.Select<ShareLink>().Where(x => x.Id == legacy.Id).ToOneAsync();
    Check(migrated.Password is null && migrated.PasswordHash is not null && migrated.AccessToken?.Length == 64, "Legacy password/token migration failed");
    Check((await service.ReadAsync(migrated.AccessToken!, "legacy-password")).Categories.Count == 1, "Migrated share unusable");
    Console.WriteLine("SHARE_HASH_SCOPE_EXPIRY_REVOCATION_AND_LEGACY_MIGRATION_OK");
}
finally { Directory.Delete(shareDirectory, true); }

// 使用同一缓存和真实 SQLite 查询覆盖并发冷启动、权限隔离及写入后的条件请求。
// 使用实际签发的 JWT 验证中间件、续期和并发重置的版本边界。
static async Task CheckAuthAsync(IFreeSql orm, TenantSessionCache sessions, SuperAdminService admin)
{
    var hasher = new PasswordHasher<Tenant>();
    var options = Options.Create(new JwtOptions { SecretKey = Convert.ToHexString(RandomNumberGenerator.GetBytes(32)) });
    var auth = new AuthService(orm, hasher, new JwtTokenService(options),
        new EmailService(orm, NullLogger<EmailService>.Instance), sessions);
    var original = Guid.NewGuid().ToString("N");
    var tenant = await admin.CreateTenantAsync(new() { Name = "会话测试", Email = "session@example.com", Password = original });
    Check(tenant.LinkCount == 0 && await orm.Select<SiteSetting>().Where(s => s.TenantId == tenant.Id).AnyAsync(),
        "Tenant creation missed site settings");
    var context = new TenantContext(tenant.Id, tenant.Id, tenant.Name, tenant.Email!, tenant.Name);
    var accessor = new TenantContextAccessor();
    var middleware = new TenantContextMiddleware(http =>
    {
        Check(accessor.Current?.TenantId == tenant.Id, "Tenant context missing");
        http.Response.StatusCode = 204;
        return Task.CompletedTask;
    }, accessor);

    async Task<int> Status(string jwt, bool legacy = false)
    {
        var claims = new JwtSecurityTokenHandler().ReadJwtToken(jwt).Claims.ToList();
        Check(claims.Any(c => c.Type == "tv"), "JWT session version missing");
        if (legacy) claims.RemoveAll(c => c.Type == "tv");
        var http = new DefaultHttpContext { User = new ClaimsPrincipal(new ClaimsIdentity(claims, "Bearer")) };
        await middleware.InvokeAsync(http, sessions);
        return http.Response.StatusCode;
    }

    async Task<string> Login(string password) =>
        (await auth.LoginAsync(new() { Email = tenant.Email!, Password = password })).Token;

    var first = await Login(original);
    Check(await Status(first) == 204 && await Status(first, true) == 204, "Version zero JWT rejected");
    var changed = Guid.NewGuid().ToString("N");
    await auth.ChangePasswordAsync(tenant.Id, original, changed);
    Check(await Status(first) == 401 && await Status(first, true) == 401, "Password change left stale JWT");
    try { await auth.RenewTokenAsync(context, 0); throw new Exception("Stale JWT renewed"); }
    catch (InvalidOperationException) { }
    var second = await Login(changed);
    Check(await Status(second) == 204, "New JWT rejected after password change");
    await admin.ToggleTenantActiveAsync(tenant.Id);
    Check(await Status(second) == 401, "Disabled tenant kept session");
    await admin.ToggleTenantActiveAsync(tenant.Id);
    Check(await Status(second) == 401, "Reactivation restored stale JWT");
    var third = await Login(changed);
    Check(await Status(third) == 204, "JWT rejected after reactivation");
    await admin.ResetPasswordAsync(tenant.Id, original);
    Check(await Status(third) == 401, "Admin reset left stale JWT");
    var fourth = await Login(original);
    Check(await Status(fourth) == 204, "JWT rejected after admin reset");

    var raw = Convert.ToHexString(RandomNumberGenerator.GetBytes(32));
    var reset = new PasswordResetToken
    {
        Id = Guid.NewGuid(), UserId = tenant.Id, Token = Convert.ToHexString(SHA256.HashData(Encoding.UTF8.GetBytes(raw))),
        CreatedAt = DateTime.UtcNow, ExpiresAt = DateTime.UtcNow.AddMinutes(1)
    };
    await orm.Insert(reset).ExecuteAffrowsAsync();
    async Task<bool> Consume(string value)
    {
        try { await auth.ConfirmPasswordResetAsync(value, changed); return true; }
        catch (InvalidOperationException) { return false; }
    }
    Check(!await Consume(reset.Token), "Stored digest accepted as a reset credential");
    var attempts = await Task.WhenAll(Enumerable.Range(0, 4).Select(_ => Task.Run(() => Consume(raw))));
    Check(attempts.Count(success => success) == 1 && !await Consume(raw) &&
        (await orm.Select<PasswordResetToken>().Where(t => t.Id == reset.Id).FirstAsync()).IsUsed &&
        (await orm.Select<Tenant>().Where(t => t.Id == tenant.Id).FirstAsync()).TokenVersion == 4,
        "Reset token was not consumed exactly once");
    Check(await Status(fourth) == 401 && await Status(await Login(changed)) == 204, "Reset session invalidation failed");
    Console.WriteLine("JWT_REVOCATION_AND_ATOMIC_PASSWORD_RESET_OK");
}

static async Task CheckPortalAsync(IFreeSql orm, PortalCacheService cache, PortalService service, SuperAdminService admin, Guid tenantId)
{
    var owner = new TenantContext(tenantId, tenantId, "用户", "test@example.com", "迁移租户");
    var editor = owner with { IsSuperAdmin = true };
    var publicTarget = editor with { TenantId = Tenant.PublicTenantId };
    await orm.Insert(new Tenant { Id = Tenant.PublicTenantId, Name = "公共导航" }).ExecuteAffrowsAsync();

    async Task<(PortalResponse? Body, string Tag, bool Hit)> Get(TenantContext? viewer, bool publicView = false, string? validator = null)
    {
        var context = new DefaultHttpContext();
        context.Request.Method = HttpMethods.Get;
        if (validator is not null) context.Request.Headers.IfNoneMatch = validator;
        var accessor = new TenantContextAccessor();
        if (viewer is not null) accessor.Set(viewer);
        var controller = new PortalController(service, accessor) { ControllerContext = new() { HttpContext = context } };
        var result = await controller.Get(publicView);
        var headers = context.Response.Headers;
        var tag = headers.ETag.ToString();
        var timing = headers["Server-Timing"].ToString();
        var vary = headers.GetCommaSeparatedValues("Vary");
        Check(tag.StartsWith("W/\"") && headers.CacheControl == "private, no-cache", "Missing portal cache validators");
        Check(vary.Contains("Authorization") && vary.Contains("Accept-Encoding"), "Portal Vary missing");
        Check(timing.Contains("db;dur=") && timing.Contains("total;dur=") &&
            (timing.StartsWith("cache;desc=hit") || timing.StartsWith("cache;desc=miss")), "Portal timing missing");
        var hit = timing.StartsWith("cache;desc=hit");
        if (result is StatusCodeResult { StatusCode: 304 }) return (null, tag, hit);
        var file = (FileContentResult)result;
        return (JsonSerializer.Deserialize<PortalResponse>(file.FileContents, JsonSerializerOptions.Web)!, tag, hit);
    }

    // 暂停第一个查询，让其余请求在快照生成前加入等待。
    var queries = 0;
    var started = new TaskCompletionSource(TaskCreationOptions.RunContinuationsAsynchronously);
    using var release = new ManualResetEventSlim();
    void CountQuery(object? sender, FreeSql.Aop.CurdBeforeEventArgs args)
    {
        if (Interlocked.Increment(ref queries) != 1) return;
        started.SetResult();
        Check(release.Wait(TimeSpan.FromSeconds(10)), "Cold portal load timed out");
    }
    orm.Aop.CurdBefore += CountQuery;
    var first = Task.Run(() => Get(owner));
    await started.Task.WaitAsync(TimeSpan.FromSeconds(10));
    var requests = Enumerable.Range(0, 10).Select(_ => Get(owner)).ToArray();
    release.Set();
    var cold = await first;
    var others = await Task.WhenAll(requests);
    Check(!cold.Hit && others.All(item => item.Hit && item.Tag == cold.Tag) && queries == 4, "Portal cold reads were not coalesced");
    Check(cold.Body is { CanEdit: true, IsAuthenticated: true, Editor: not null } && cold.Body.Tenant.Id == tenantId &&
        cold.Body.FeaturedLinks.Single().ClickCount == 37, "Private portal data incorrect");
    var warm = await Get(owner, validator: $"\"other\", {cold.Tag[2..]}");
    Check(warm is { Hit: true, Body: null } && warm.Tag == cold.Tag && queries == 4, "Weak comparison or warm query count failed");
    Check((await Get(owner, validator: "*")).Body is null, "Wildcard If-None-Match failed");
    orm.Aop.CurdBefore -= CountQuery;

    var otherId = Guid.NewGuid();
    await orm.Insert(new Tenant { Id = otherId, Name = "其他租户" }).ExecuteAffrowsAsync();
    var other = owner with { UserId = otherId, TenantId = otherId };
    var otherRead = await Get(other, validator: cold.Tag);
    Check(otherRead.Body?.Tenant.Id == otherId && otherRead.Body.Categories.Count == 0, "Private tenant cache collision");
    await admin.ToggleTenantActiveAsync(otherId);
    var disabled = new TenantContextAccessor();
    disabled.Set(other);
    var disabledController = new PortalController(service, disabled) { ControllerContext = new() { HttpContext = new DefaultHttpContext() } };
    Check(await disabledController.Get() is NotFoundObjectResult, "Disabled tenant retained a readable portal");
    await admin.ToggleTenantActiveAsync(otherId);
    Check((await Get(other)).Body?.Tenant.Id == otherId, "Tenant portal did not recover after reactivation");

    var anonymous = await Get(null, true, cold.Tag);
    Check((await Get(null, false, anonymous.Tag)) is { Hit: false, Body: null }, "Public view flag missing from cache key");
    var loggedIn = await Get(owner, true, anonymous.Tag);
    var editable = await Get(editor, true, loggedIn.Tag);
    Check(anonymous.Body is { IsAuthenticated: false, CanEdit: false, Editor: null } &&
        anonymous.Body.Tenant.Id == Tenant.PublicTenantId && anonymous.Body.Categories.Count == 0, "Private portal leaked to anonymous");
    Check(loggedIn.Body is { IsAuthenticated: true, CanEdit: false, Editor: null } &&
        loggedIn.Body.Tenant.Id == Tenant.PublicTenantId, "Authenticated public view mixed with anonymous");
    Check(editable.Body is { CanEdit: true, Editor: not null } && editable.Body.Tenant.Id == Tenant.PublicTenantId, "Public editor mixed with reader");
    var categories = new CategoryService(orm, cache);
    var links = new NavigationLinkService(orm, cache);
    var category = await categories.CreateAsync(new() { Name = "新分类" }, publicTarget);
    var created = await Get(editor, true, editable.Tag);
    Check(!created.Hit && created.Body?.Categories.Single().Id == category.Id, "Stale portal after category create");
    await categories.UpdateAsync(category.Id, new() { Name = "已更名" }, publicTarget);
    var renamed = await Get(editor, true, created.Tag);
    Check(renamed.Body?.Categories.Single().Name == "已更名", "Stale portal after category rename");
    var link = await links.CreateAsync(new() { CategoryId = category.Id, Title = "新链接", Url = "https://example.com" }, publicTarget);
    await Task.WhenAll(Enumerable.Range(0, 12).Select(i => Task.Run(() =>
        service.RecordClickAsync(link.Id, i % 2 == 0 ? null : owner))));
    Check((await orm.Select<Bookmark>().Where(b => b.Id == link.Id).FirstAsync()).ClickCount == 12,
        "Public anonymous or authenticated clicks lost");
    var added = await Get(null, true, anonymous.Tag);
    Check(!added.Hit && added.Body?.Categories.Single().Links.Single().Id == link.Id, "Stale anonymous portal after link create");
    Check((await Get(owner, true, loggedIn.Tag)).Body?.Categories.Single().Links.Single().Id == link.Id, "Stale authenticated public portal");
    await links.UpdateAsync(link.Id, new() { CategoryId = category.Id, Title = "已修改", Url = "https://example.com" }, publicTarget);
    var updated = await Get(null, true, added.Tag);
    Check(updated.Tag != added.Tag && updated.Body?.Categories.Single().Links.Single().Title == "已修改", "Stale portal after link update");
    await links.DeleteAsync(link.Id, publicTarget);
    var removed = await Get(null, true, updated.Tag);
    Check(removed.Body?.Categories.Count == 0 && removed.Tag == anonymous.Tag, "Link deletion or deterministic ETag failed");
    var empty = await Get(editor, true);
    await categories.DeleteAsync(category.Id, publicTarget);
    Check((await Get(editor, true, empty.Tag)).Body?.Categories.Count == 0, "Stale portal after category delete");
    Check((await Get(owner, validator: cold.Tag)) is { Hit: true, Body: null }, "Public edits invalidated private tenant");
    await new SiteSettingService(orm, cache).UpdateAsync(new() { Title = "站点改名" }, owner);
    var changed = await Get(owner, validator: cold.Tag);
    Check(!changed.Hit && changed.Body?.Site.Title == "站点改名", "Stale portal after settings change");
    await admin.UpdateTenantAsync(tenantId, "租户改名", null);
    var renamedTenant = await Get(owner, validator: changed.Tag);
    Check(renamedTenant.Body?.Tenant.Name == "租户改名", "Stale portal after tenant edit");
    cache.InvalidateAll();
    Check((await Get(owner, validator: renamedTenant.Tag)) is { Hit: false, Body: null }, "Global invalidation failed");
    Console.WriteLine("PORTAL_CACHE_COALESCING_ISOLATION_INVALIDATION_AND_ETAG_OK");
}

sealed class UpdateTestLifetime : Microsoft.Extensions.Hosting.IHostApplicationLifetime
{
    public volatile bool Stopped;
    public CancellationToken ApplicationStarted => CancellationToken.None;
    public CancellationToken ApplicationStopping => CancellationToken.None;
    public CancellationToken ApplicationStopped => CancellationToken.None;
    public void StopApplication() => Stopped = true;
}
sealed class ApplicationPackageHandler(bool corrupt) : HttpMessageHandler
{
    public bool NullManifest { get; set; }
    public bool FailQueries { get; set; }
    protected override Task<HttpResponseMessage> SendAsync(HttpRequestMessage request, CancellationToken token)
    {
        if (FailQueries && !request.RequestUri!.AbsolutePath.EndsWith("app.zip")) throw new HttpRequestException("Simulated GitHub query outage");
        using var stream = new MemoryStream();
        using (var zip = new System.IO.Compression.ZipArchive(stream, System.IO.Compression.ZipArchiveMode.Create, true))
            foreach (var name in new[] { "NestHub.Api.dll", "NestHub.Api.runtimeconfig.json", "wwwroot/index.html" })
            { var entry = zip.CreateEntry(name); entry.LastWriteTime = new DateTimeOffset(2026,1,1,0,0,0,TimeSpan.Zero); using var writer = new StreamWriter(entry.Open()); writer.Write(name.EndsWith("runtimeconfig.json") ? "{\"runtimeOptions\":{\"tfm\":\"net10.0\"}}" : "test"); }
        var bytes = stream.ToArray();
        var hash = Convert.ToHexString(System.Security.Cryptography.SHA256.HashData(bytes));
        var package = new JsonObject { ["url"] = "https://github.com/sunnyfancore/NestHub/releases/download/app-test/app.zip", ["size"] = bytes.Length, ["sha256"] = corrupt ? new string('0',64) : hash };
        var manifest = new JsonObject { ["revision"] = new string('b',40), ["runtime"] = "net10.0", ["packages"] = new JsonObject { ["linux-x64"] = package, ["linux-arm64"] = package.DeepClone() } };
        HttpContent content = request.RequestUri!.AbsolutePath.EndsWith("app.zip") ? new ByteArrayContent(bytes) :
            new StringContent(request.RequestUri.AbsolutePath.Contains("/compare/") ? "{\"status\":\"ahead\"}" : request.RequestUri.Host == "api.github.com" ? """[{"draft":false,"tag_name":"app-test","assets":[{"name":"manifest.json","browser_download_url":"https://github.com/sunnyfancore/NestHub/releases/download/app-test/manifest.json"}]}]""" : NullManifest ? "null" : manifest.ToJsonString());
        return Task.FromResult(new HttpResponseMessage(HttpStatusCode.OK) { Content = content });
    }
}
