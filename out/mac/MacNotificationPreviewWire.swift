import Darwin
import Foundation

enum MacNotificationPreviewWire {
    static func redeem(_ token: String, at socketPath: String, before windowDeadline: DispatchTime) -> WindowPreviewRedemption {
        let deadline = min(windowDeadline, DispatchTime.now() + .milliseconds(500))
        var address = sockaddr_un()
        let path = Array(socketPath.utf8CString)
        guard path.count <= MemoryLayout.size(ofValue: address.sun_path), DispatchTime.now() < deadline else {
            return failure(before: deadline)
        }
        address.sun_family = sa_family_t(AF_UNIX)
        address.sun_len = UInt8(MemoryLayout<sockaddr_un>.size)
        withUnsafeMutableBytes(of: &address.sun_path) { bytes in
            bytes.copyBytes(from: path.map { UInt8(bitPattern: $0) })
        }
        let fd = Darwin.socket(AF_UNIX, SOCK_STREAM, 0)
        guard fd >= 0 else { return .connectionFailed }
        defer { close(fd) }
        var noSignal: Int32 = 1
        let flags = fcntl(fd, F_GETFL)
        guard flags >= 0, fcntl(fd, F_SETFL, flags | O_NONBLOCK) == 0,
              setsockopt(fd, SOL_SOCKET, SO_NOSIGPIPE, &noSignal, socklen_t(MemoryLayout<Int32>.size)) == 0 else {
            return .connectionFailed
        }
        let connected = withUnsafePointer(to: &address) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                connect(fd, $0, socklen_t(MemoryLayout<sockaddr_un>.size))
            }
        }
        if connected != 0 {
            guard [EINPROGRESS, EALREADY, EINTR].contains(errno), ready(fd, for: Int16(POLLOUT), before: deadline) else {
                return failure(before: deadline)
            }
            var status: Int32 = 0
            var length = socklen_t(MemoryLayout<Int32>.size)
            guard getsockopt(fd, SOL_SOCKET, SO_ERROR, &status, &length) == 0, status == 0 else {
                return .connectionFailed
            }
        }
        return exchange(token, on: fd, before: deadline)
    }

    // Uses a single budget for the request and response. A short write continues the same
    // frame on the same socket. It never reconnects or redeems a token a second time.
    static func exchange(_ token: String, on fd: Int32, before deadline: DispatchTime,
                         write: (Int32, UnsafeRawPointer, Int) -> Int = { Darwin.write($0, $1, $2) }) -> WindowPreviewRedemption {
        let request = ["method": "desktop.notifications.preview", "params": ["token": token]] as [String: Any]
        guard var frame = try? JSONSerialization.data(withJSONObject: request) else { return .invalidResponse }
        frame.append(10)
        let sent = frame.withUnsafeBytes { bytes in
            guard let base = bytes.baseAddress else { return false }
            var offset = 0
            while offset < bytes.count, ready(fd, for: Int16(POLLOUT), before: deadline) {
                let count = write(fd, base.advanced(by: offset), bytes.count - offset)
                if count > 0 { offset += count }
                else if count == 0 || ![EINTR, EAGAIN, EWOULDBLOCK].contains(errno) { return false }
            }
            return offset == bytes.count
        }
        guard sent else { return failure(before: deadline) }

        let limit = 4096
        var response = Data()
        var buffer = [UInt8](repeating: 0, count: limit)
        while response.count < limit, ready(fd, for: Int16(POLLIN), before: deadline) {
            let count = Darwin.read(fd, &buffer, limit - response.count)
            if count < 0, [EINTR, EAGAIN, EWOULDBLOCK].contains(errno) { continue }
            guard count > 0 else { return failure(before: deadline) }
            let chunk = buffer.prefix(count)
            if let end = chunk.firstIndex(of: 10) {
                response.append(contentsOf: chunk.prefix(upTo: end))
                guard DispatchTime.now() < deadline else { return .timedOut }
                guard let decoded = (try? JSONSerialization.jsonObject(with: response)) as? [String: Any],
                      decoded["ok"] as? Bool == true else { return .invalidResponse }
                if let content = decoded["result"] as? [String: Any] { return .preview(content) }
                return decoded["result"] == nil || decoded["result"] is NSNull ? .withheld : .invalidResponse
            }
            response.append(contentsOf: chunk)
        }
        return response.count == limit ? .invalidResponse : failure(before: deadline)
    }

    private static func ready(_ fd: Int32, for events: Int16, before deadline: DispatchTime) -> Bool {
        var descriptor = pollfd(fd: fd, events: events, revents: 0)
        while true {
            let now = DispatchTime.now()
            guard now < deadline else { return false }
            let ns = deadline.uptimeNanoseconds - now.uptimeNanoseconds
            let milliseconds = Int32(clamping: ns / 1_000_000 + 1)
            let count = poll(&descriptor, 1, milliseconds)
            if count > 0 {
                return DispatchTime.now() < deadline && descriptor.revents & (events | Int16(POLLERR | POLLHUP)) != 0
            }
            if count == 0 || errno != EINTR { return false }
        }
    }

    private static func failure(before deadline: DispatchTime) -> WindowPreviewRedemption {
        DispatchTime.now() >= deadline ? .timedOut : .connectionFailed
    }
}
