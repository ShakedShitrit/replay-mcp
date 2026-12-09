#include "pch.h"
#include "Dispatcher.h"
#include "PipeServer.h"

Responder::Responder(std::weak_ptr<PipeConnection> conn, json id)
    : state_(std::make_shared<State>(State{std::move(conn), std::move(id)})) {}

void Responder::Send(json msg) const
{
    if (state_->done)
        return;
    state_->done = true;
    if (state_->id.is_null())
        return; // notification: no reply expected
    msg["jsonrpc"] = "2.0";
    msg["id"] = state_->id;
    if (auto conn = state_->conn.lock())
        conn->Send(msg.dump(-1, ' ', false, json::error_handler_t::replace));
}

void Responder::Ok(json result) const
{
    Send(json{{"result", std::move(result)}});
}

void Responder::Fail(int code, const std::string& message) const
{
    Send(json{{"error", {{"code", code}, {"message", message}}}});
}

void Dispatcher::Register(const std::string& method, std::string summary, Handler handler)
{
    handlers_[method] = Entry{std::move(summary), std::move(handler)};
}

void Dispatcher::Handle(const std::shared_ptr<PipeConnection>& conn, const std::string& line)
{
    json req;
    try
    {
        req = json::parse(line);
    }
    catch (const json::exception& e)
    {
        Responder(conn, 0).Fail(rpc::kParseError, e.what());
        return;
    }
    const json id = req.contains("id") ? req["id"] : json();
    Responder reply(conn, id);
    if (!req.is_object() || !req.contains("method") || !req["method"].is_string())
    {
        reply.Fail(rpc::kInvalidRequest, "missing method");
        return;
    }
    const auto method = req["method"].get<std::string>();
    const auto it = handlers_.find(method);
    if (it == handlers_.end())
    {
        reply.Fail(rpc::kMethodNotFound, "unknown method " + method);
        return;
    }
    const json params = req.contains("params") && req["params"].is_object() ? req["params"] : json::object();
    try
    {
        it->second.handler(params, reply);
    }
    catch (const RpcError& e)
    {
        reply.Fail(e.code, e.what());
    }
    catch (const json::exception& e)
    {
        reply.Fail(rpc::kInvalidParams, e.what());
    }
    catch (const std::exception& e)
    {
        reply.Fail(rpc::kInternal, e.what());
    }
}

void Dispatcher::AddJob(std::unique_ptr<Job> job)
{
    jobs_.push_back(std::move(job));
}

void Dispatcher::TickJobs(float real_dt)
{
    // Jobs may add jobs while ticking, so tick a moved-out batch and merge afterwards.
    auto batch = std::move(jobs_);
    jobs_.clear();
    std::vector<std::unique_ptr<Job>> keep;
    for (auto& job : batch)
    {
        bool done = true;
        try
        {
            done = job->Tick(real_dt);
        }
        catch (const std::exception& e)
        {
            job->Cancel(std::string("job failed: ") + e.what());
        }
        if (!done)
            keep.push_back(std::move(job));
    }
    for (auto& job : jobs_)
        keep.push_back(std::move(job));
    jobs_ = std::move(keep);
}

void Dispatcher::CancelJobs(const std::string& reason)
{
    auto jobs = std::move(jobs_);
    jobs_.clear();
    for (auto& j : jobs)
        j->Cancel(reason);
}

bool Dispatcher::HasExclusiveJob() const
{
    return std::ranges::any_of(jobs_, [](const auto& j) { return j->Exclusive(); });
}

json Dispatcher::Methods() const
{
    json out = json::object();
    for (const auto& [name, entry] : handlers_)
        out[name] = entry.summary;
    return out;
}
