using System.Diagnostics;
using Microsoft.AspNetCore.Authorization;
using Microsoft.AspNetCore.Mvc;
using Microsoft.Net.Http.Headers;
using NestHub.Api.Infrastructure.MultiTenancy;
using NestHub.Api.Services;

namespace NestHub.Api.Controllers;

[ApiController]
[Route("api/portal")]
public sealed class PortalController : ControllerBase
{
    private readonly PortalService _portalService;
    private readonly TenantContextAccessor _tenantContextAccessor;

    public PortalController(PortalService portalService, TenantContextAccessor tenantContextAccessor)
    {
        _portalService = portalService;
        _tenantContextAccessor = tenantContextAccessor;
    }

    /// <summary>按客户端的实体标签校验当前视图，内容未变时只返回响应头。</summary>
    [HttpGet]
    [AllowAnonymous]
    public async Task<IActionResult> Get([FromQuery] bool? publicView = null)
    {
        try
        {
            var started = Stopwatch.GetTimestamp();
            var read = await _portalService.GetSnapshotAsync(_tenantContextAccessor.Current, publicView);
            var snapshot = read.Snapshot;
            var headers = Response.Headers;
            headers.ETag = snapshot.ETag.ToString();
            headers.CacheControl = "private, no-cache";
            headers.AppendCommaSeparatedValues(HeaderNames.Vary, HeaderNames.Authorization, HeaderNames.AcceptEncoding);
            var matches = Request.GetTypedHeaders().IfNoneMatch?.Any(tag =>
                tag.Equals(EntityTagHeaderValue.Any) || tag.Compare(snapshot.ETag, useStrongComparison: false)) == true;
            headers["Server-Timing"] = FormattableString.Invariant(
                $"cache;desc={(read.Hit ? "hit" : "miss")}, db;dur={read.DbMilliseconds:F1}, total;dur={Stopwatch.GetElapsedTime(started).TotalMilliseconds:F1}");

            return matches
                ? StatusCode(StatusCodes.Status304NotModified)
                : File(snapshot.Json, "application/json; charset=utf-8");
        }
        catch (KeyNotFoundException ex)
        {
            return NotFound(new { message = ex.Message });
        }
    }

    /// <summary>搜索当前视图，客户端断开时取消查询。</summary>
    [HttpGet("search")]
    [AllowAnonymous]
    public async Task<IActionResult> Search([FromQuery] string keyword, [FromQuery] bool? publicView = null)
    {
        return Ok(await _portalService.SearchAsync(keyword, _tenantContextAccessor.Current, publicView, HttpContext.RequestAborted));
    }

    /// <summary>为当前用户可见的链接记录一次点击。</summary>
    [HttpPost("links/{id:guid}/click")]
    [AllowAnonymous]
    public async Task<IActionResult> Click(Guid id)
    {
        try
        {
            await _portalService.RecordClickAsync(id, _tenantContextAccessor.Current, HttpContext.RequestAborted);
            return NoContent();
        }
        catch (KeyNotFoundException ex)
        {
            return NotFound(new { message = ex.Message });
        }
        catch (UnauthorizedAccessException)
        {
            return Forbid();
        }
    }
}
