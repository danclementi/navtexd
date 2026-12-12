package update

// PublicKey is the project's release-signing public key (base64 ed25519, made by navtexsign keygen). navtexd installs only
// packages whose SHA256SUMS file is signed with the matching private key, which is kept by the maintainer and never in
// the repository. (A var so that a test build can use a test key.)
var PublicKey = "W5yFc1t4stpDTzkWnlBViMlPkk12Q5K9FXHjzx+MOIY="
