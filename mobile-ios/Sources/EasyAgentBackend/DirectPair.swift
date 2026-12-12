import CryptoKit
import Foundation
import Darwin

private final class NoPairRedirect: NSObject, URLSessionTaskDelegate {
    func urlSession(_ session: URLSession, task: URLSessionTask,
                    willPerformHTTPRedirection response: HTTPURLResponse,
                    newRequest request: URLRequest,
                    completionHandler: @escaping (URLRequest?) -> Void) {
        completionHandler(nil)
    }
}

public struct DirectPair: Sendable {
    private let raw: String
    private let base: URL
    private let endpoint: URL
    private let ticket: String
    private let key: SymmetricKey

    public init(_ code: String) throws {
        let fields = code.components(separatedBy: "|")
        guard fields.count == 6, fields[0] == "EA1",
              let port = UInt16(fields[2]), port > 0,
              let claimPort = UInt16(fields[3]), claimPort > 0,
              Data(base64Encoded: fields[4])?.count == 32,
              let secret = Data(base64Encoded: fields[5]), secret.count == 32 else { throw RelayError.invalidCode }
        let ip = fields[1]
        var v4 = in_addr()
        var v6 = in6_addr()
        let host: String
        guard !ip.utf8.contains(0) else { throw RelayError.invalidCode }
        if inet_pton(AF_INET, ip, &v4) == 1 {
            let n = UInt32(bigEndian: v4.s_addr)
            guard n >> 24 != 127, n >> 24 != 0, n >> 16 != 0xa9fe, n >> 24 < 224 else { throw RelayError.invalidCode }
            host = ip
        } else if inet_pton(AF_INET6, ip, &v6) == 1 {
            let bytes = withUnsafeBytes(of: v6) { Array($0) }
            guard bytes[0] != 0xff, !(bytes[0] == 0xfe && bytes[1] & 0xc0 == 0x80),
                  bytes.prefix(10).contains(where: { $0 != 0 }) else { throw RelayError.invalidCode }
            host = "[\(ip)]"
        } else { throw RelayError.invalidCode }
        guard let address = URL(string: "http://\(host):\(port)"),
              let url = URL(string: "http://\(host):\(claimPort)/pair") else { throw RelayError.invalidCode }
        raw = code
        base = address
        endpoint = url
        ticket = fields[4]
        key = SymmetricKey(data: secret)
    }

    func open(_ data: Data) throws -> (Host, String) {
        guard data.count == 92 else { throw RelayError.invalidCode }
        let box = try AES.GCM.SealedBox(combined: data)
        let plain = try AES.GCM.open(box, using: key, authenticating: Data(raw.utf8))
        guard let token = String(data: plain, encoding: .ascii),
              token.allSatisfy({ $0.isHexDigit }) else { throw RelayError.invalidCode }
        return (Host(name: "我的电脑 · 直连", baseURL: base), token)
    }

    public func claim() async throws -> (Host, String) {
        var request = URLRequest(url: endpoint, timeoutInterval: 10)
        request.httpMethod = "POST"
        request.setValue(ticket, forHTTPHeaderField: "X-EA-Ticket")
        let session = URLSession(configuration: .ephemeral, delegate: NoPairRedirect(), delegateQueue: nil)
        defer { session.invalidateAndCancel() }
        do {
            let (bytes, response) = try await session.bytes(for: request)
            guard (response as? HTTPURLResponse)?.statusCode == 200 else { throw RelayError.invalidCode }
            var data = Data()
            for try await byte in bytes {
                guard data.count < 92 else { throw RelayError.invalidCode }
                data.append(byte)
            }
            return try open(data)
        } catch {
            throw NSError(domain: "EasyAgent.DirectPair", code: 1, userInfo: [NSLocalizedDescriptionKey:
                "直连配对失败。请确认已允许访问本地网络，手机与电脑在同一网络，重新生成二维码后再试。"])
        }
    }
}
