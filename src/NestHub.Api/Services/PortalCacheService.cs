using System.Collections.Concurrent;
using System.Security.Cryptography;
using System.Text.Json;
using Microsoft.AspNetCore.Mvc;
using Microsoft.Extensions.Caching.Memory;
using Microsoft.Extensions.Options;
using Microsoft.Net.Http.Headers;
using NestHub.Api.Contracts.Portal;

namespace NestHub.Api.Services;

internal readonly record struct PortalView(Guid TenantId, bool PublicView, bool IsAuthenticated, bool CanEdit);
internal sealed record PortalSnapshot(byte[] Json, EntityTagHeaderValue ETag);
internal readonly record struct PortalRead(PortalSnapshot Snapshot, bool Hit, double DbMilliseconds);

/// <summary>按目标租户和视图缓存已序列化的门户，同一版本的并发请求共享一次加载。</summary>
public sealed class PortalCacheService(IMemoryCache cache, IOptions<JsonOptions> jsonOptions)
{
    private readonly record struct CacheKey(PortalView View, long Version);
    private readonly ConcurrentDictionary<Guid, long> _versions = new();
    private readonly ConcurrentDictionary<CacheKey, TaskCompletionSource<PortalRead>> _pending = new();

    /// <summary>写入成功后让该租户的所有视图和正在加载的旧快照失效。</summary>
    public void InvalidateTenant(Guid tenantId) =>
        _versions.AddOrUpdate(tenantId, 1, static (_, version) => version + 1);

    /// <summary>批量变更时推进所有已访问租户的版本，避免复用旧版本号。</summary>
    public void InvalidateAll()
    {
        foreach (var tenantId in _versions.Keys)
            InvalidateTenant(tenantId);
    }

    // 先查缓存再竞争加载权。写入与加载重叠时，所有等待者都改读新版本。
    internal async Task<PortalRead> GetAsync(PortalView view, Func<PortalView, Task<(PortalResponse, double)>> load)
    {
        while (true)
        {
            var key = new CacheKey(view, _versions.GetOrAdd(view.TenantId, 0));
            if (cache.TryGetValue(key, out PortalSnapshot? snapshot) && snapshot is not null)
                return new PortalRead(snapshot, true, 0);

            // SQLite 可能同步执行查询，必须在执行前发布可异步等待的任务。
            var candidate = new TaskCompletionSource<PortalRead>(TaskCreationOptions.RunContinuationsAsynchronously);
            var pending = _pending.GetOrAdd(key, candidate);
            if (pending == candidate)
            {
                try
                {
                    candidate.SetResult(await LoadAsync(key, load));
                }
                catch (Exception ex)
                {
                    candidate.SetException(ex);
                }
                finally
                {
                    _pending.TryRemove(key, out _);
                }
            }

            var read = await pending.Task;
            if (_versions[view.TenantId] == key.Version)
                return pending == candidate ? read : new PortalRead(read.Snapshot, true, 0);
        }
    }

    private async Task<PortalRead> LoadAsync(CacheKey key, Func<PortalView, Task<(PortalResponse, double)>> load)
    {
        // 首次查询缓存与取得加载权之间，另一个请求可能已完成加载。
        if (cache.TryGetValue(key, out PortalSnapshot? existing) && existing is not null)
            return new PortalRead(existing, true, 0);

        var (portal, dbMilliseconds) = await load(key.View);
        var json = JsonSerializer.SerializeToUtf8Bytes(portal, jsonOptions.Value.JsonSerializerOptions);
        var tag = new EntityTagHeaderValue($"\"{Convert.ToHexString(SHA256.HashData(json))}\"", isWeak: true);
        var snapshot = new PortalSnapshot(json, tag);
        // 点击计数单独写库，绝对过期时间限制其在门户中的显示延迟。
        if (_versions[key.View.TenantId] == key.Version)
            cache.Set(key, snapshot, TimeSpan.FromSeconds(30));
        return new PortalRead(snapshot, false, dbMilliseconds);
    }
}
