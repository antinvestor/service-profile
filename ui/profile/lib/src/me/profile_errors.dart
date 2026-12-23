import 'package:connectrpc/connect.dart' show ConnectException;

/// What to show when a profile call fails.
///
/// A Connect error carries the server's code and message, which is what tells
/// a person (and a bug report) whether it was the network, the token or the
/// request. Anything else is shown as it is.
String profileErrorText(Object error) {
  if (error is ConnectException) {
    final message = error.message.isEmpty ? 'request failed' : error.message;
    return '${error.code.name}: $message';
  }
  return error.toString();
}
