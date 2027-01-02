# Changelog

## [0.100.1](https://github.com/this-is-tobi/rta/compare/v0.100.0...v0.100.1) (2027-01-02)


### Bug Fixes

* **cert:** inspecting a file asks no address that the file names ([510873d](https://github.com/this-is-tobi/rta/commit/510873da32e9b6c229d54f7e7cbb816dd3c7da5d))
* **cert:** no signature is checked with an RSA key past 16384 bits ([c93f7f3](https://github.com/this-is-tobi/rta/commit/c93f7f3d17c0a830df2ea12c41e0873d43c987d9))
* **chart:** what is set in extraArgs reaches the server ([ba6fd89](https://github.com/this-is-tobi/rta/commit/ba6fd89ce3807b4988435e13629695736168312d))
* **cli:** --help after a word that is no command says so ([a3e9038](https://github.com/this-is-tobi/rta/commit/a3e90389d371714b18d16b9bd7a18a5dca0260ca))
* **cli:** a mistyped plugin name leads to the plugin ([b7c7265](https://github.com/this-is-tobi/rta/commit/b7c7265dd6b24b953fabf1d298f019445bef7592))
* **consent:** how many questions are alike is counted on what the client sent ([4eed9b3](https://github.com/this-is-tobi/rta/commit/4eed9b3f6a600c3a7b7f7a67bd1d733b75c60283))
* **fs:** a hash and a scan an agent asks for end after thirty seconds ([39adae7](https://github.com/this-is-tobi/rta/commit/39adae7f86a999ca37cd84dadae272b36d578550))
* **git:** a ? in a password does not end it, and a ref to push is no password ([e1aa93d](https://github.com/this-is-tobi/rta/commit/e1aa93db77a5aee575369a4be2e872593c5558cb))
* **git:** a blame makes an agent no more rows than an answer holds ([cf295d0](https://github.com/this-is-tobi/rta/commit/cf295d0ab6fbac06474b78faa87221ddc8c368d0))
* **git:** a call reads no object once it is over, and an agent's is after thirty seconds ([4d7d86a](https://github.com/this-is-tobi/rta/commit/4d7d86aa0e1468808a2c4972e64a5ba784c43e77))
* **git:** a call waits half a minute for its turn to read, and is then told to come again ([2e19dca](https://github.com/this-is-tobi/rta/commit/2e19dca0edf39c85533b718665ad696e5819c03d))
* **git:** a diff holds the lines of one file at a time, and half a million of them ([4bc3afc](https://github.com/this-is-tobi/rta/commit/4bc3afcb1a350dad73c6c5ba90616e1b4f496980))
* **git:** a diff that is cut counts every file that is not in it, ahead of the patch ([9e76ad3](https://github.com/this-is-tobi/rta/commit/9e76ad3aed9d316eb6e0c3f8e3e5cdb3d4537b28))
* **git:** an object is no larger than it was said to be, and any good copy is read ([2f924ed](https://github.com/this-is-tobi/rta/commit/2f924ed11e7f0ada4146d3267b131ad0ea27cd33))
* **git:** an object is read to the size it states and no further ([13fa7e4](https://github.com/this-is-tobi/rta/commit/13fa7e4741c9b1eeb1dfd25434f4f977cc44a1aa))
* **git:** git.remotes and git.config mask a credential wherever it stands ([5174eb1](https://github.com/this-is-tobi/rta/commit/5174eb152175e3c4aa194751189b804d46dae7eb))
* **git:** the files at the top of a commit count among the million it may have ([3e426ea](https://github.com/this-is-tobi/rta/commit/3e426ea01c06c7c4ed4d7bd1116a2a37ce92b177))
* **hook:** a command in a short form of zsh is read as in the long one ([f334650](https://github.com/this-is-tobi/rta/commit/f334650827bddaf618e41c96a06a16f611bd8882))
* **hook:** a program that the line looks for is the one it names ([20ecdec](https://github.com/this-is-tobi/rta/commit/20ecdecc4c1e782766d1868c010ba29a29f4495b))
* **hook:** a script and a function are read with what they are given ([6178777](https://github.com/this-is-tobi/rta/commit/6178777893cfb33692b5f8ee718d39dc7134ca14))
* **hook:** the words of an array are those of the command that uses them ([26f3e45](https://github.com/this-is-tobi/rta/commit/26f3e45957ef79bc4b22a61b783da652ac156f88))
* **kv:** what locks the store is read from the store itself ([7b2b32f](https://github.com/this-is-tobi/rta/commit/7b2b32f606e13d889ae644a6e6daa9f1130af768))
* **mcp:** a call that needs no grant is paced by the size of its row ([5652318](https://github.com/this-is-tobi/rta/commit/5652318457c9a34e0dd847c4f5a26d9419d57a67))
* **mcp:** a call under way counts for all it was sent as, its JSON values included ([c675053](https://github.com/this-is-tobi/rta/commit/c6750534bcd90ea9cdcb52714cd9ccff4819890e))
* **mcp:** a lock stops the calls that wait for their turn ([53eef66](https://github.com/this-is-tobi/rta/commit/53eef667609f6ee1f093e99271771c9be29f7df6))
* **mcp:** a log that nobody reads holds up no call, and not the exit ([9270520](https://github.com/this-is-tobi/rta/commit/927052037a5cbad8b8b7c8ea65d62594a6600730))
* **mcp:** a peer with no credential cannot fill the memory ([b8d04a7](https://github.com/this-is-tobi/rta/commit/b8d04a7084590953f6a79da5c03b62bc870f6338))
* **mcp:** a proxy on the same machine can hand on the name clients asked for ([7b0dc58](https://github.com/this-is-tobi/rta/commit/7b0dc5897e0397556b8aa90369203c32286dde60))
* **mcp:** a session counts until it is gone ([33a5998](https://github.com/this-is-tobi/rta/commit/33a5998a6dd1560d38586ced4bc32994ce2681b0))
* **mcp:** a signing key the issuer withdrew stops being trusted ([43d385c](https://github.com/this-is-tobi/rta/commit/43d385c90e0d88c298e766f1cc060458490d7184))
* **mcp:** refusals sent together are slowed down before they are recorded ([f34b2e2](https://github.com/this-is-tobi/rta/commit/f34b2e2b282903b83c86ff57344d9ca22cf428cb))
* **mcp:** what one caller has under way is bounded ([6a4d2c8](https://github.com/this-is-tobi/rta/commit/6a4d2c81a400fe3b15794f9ac435445ba1ae010b))
* **mcp:** what one credential holds in memory is bounded ([f31a8a6](https://github.com/this-is-tobi/rta/commit/f31a8a6f13202d21f77273623fd2017ea0d88c80))
* **operator:** nothing is signed for a nonce no server makes ([bb726de](https://github.com/this-is-tobi/rta/commit/bb726de6fda3068e509a390434e103a7495c69b9))
* **plugin:** a declaration that lists too much is refused before it is decoded ([96062a0](https://github.com/this-is-tobi/rta/commit/96062a05ab6167775348c061dfda881190a4a88f))
* **plugin:** a plugin inherits no open file of rta's but those the command line names ([ad05a54](https://github.com/this-is-tobi/rta/commit/ad05a54aa20dd52d1b7f0b059260dd2eba332825))
* **plugin:** a plugin's input is read from no variable of rta's or of another plugin ([901de98](https://github.com/this-is-tobi/rta/commit/901de98140e9f557fb9417dc4c9452a32c7441b9))
* **plugin:** a short commit given as --ref means that commit ([d4a5a86](https://github.com/this-is-tobi/rta/commit/d4a5a860444a6a8ed3e21ac97794edf037ff23ad))
* **plugin:** a token file handed over as an open file does not stop a strict plugin ([3ca2f14](https://github.com/this-is-tobi/rta/commit/3ca2f1493983e39a7d895e6db7ace80219b68b02))
* **plugin:** git's own variables do not redirect an index ([70e8efe](https://github.com/this-is-tobi/rta/commit/70e8efed8b93e6ad5363170f053a84620d7168ba))
* **plugin:** one file has one declaration ([77dcc50](https://github.com/this-is-tobi/rta/commit/77dcc50eec3918bbfcfb953a57df976a39a36486))
* **plugin:** what rta was started with is not shown to a plugin ([69787d1](https://github.com/this-is-tobi/rta/commit/69787d12cb21e6f03622e31750f40f5b899074cc))

## [0.100.0](https://github.com/this-is-tobi/rta/compare/v0.99.0...v0.100.0) (2026-12-31)


### Features

* **audit:** kube eol lists what is out of support first ([11d5d5c](https://github.com/this-is-tobi/rta/commit/11d5d5cde8303a81cd112d8fc6072443557353cb))
* **audit:** kube eol names the namespaces and workloads that run an image ([202fe13](https://github.com/this-is-tobi/rta/commit/202fe13f7d3ed9932261490400c1ef705a8feea6))
* **findings:** a finding says where what it is about is found ([31ac2d6](https://github.com/this-is-tobi/rta/commit/31ac2d65979c9483bb4906368d7f624015fa8723))
* **fs:** say whether an account can read a file, and what on the way stops it ([24b1c6d](https://github.com/this-is-tobi/rta/commit/24b1c6d52c206b9731a22e87f6ac9a2fca00b3a6))
* **net:** say which programs are talking, to whom, and how much ([f2f448e](https://github.com/this-is-tobi/rta/commit/f2f448edf7ba1e4474dd50f16f1e1a9d06877f69))
* **pkg:** a key on the PATH page lists the ordinary doubles too ([e8bcaf4](https://github.com/this-is-tobi/rta/commit/e8bcaf4cffc686afe2af65326ee66b640785633e))
* **pkg:** say which program runs for a name, and what is wrong with $PATH ([1b98805](https://github.com/this-is-tobi/rta/commit/1b98805ae60e039a6e3180b1a4e0112aed0a9064))


### Bug Fixes

* **audit:** kube eol says when support ended before a list cuts it ([02f91de](https://github.com/this-is-tobi/rta/commit/02f91de8f1d442b3d7c737af0672941552ac42ff))
* **explain:** a plugin with no automatic tile is not said to have one ([b946ee0](https://github.com/this-is-tobi/rta/commit/b946ee036ca948701ae52bb464c6be72f516ef5c))
* **gen:** a tile of generated values is drawn when the TUI opens, and whole ([07fa2ea](https://github.com/this-is-tobi/rta/commit/07fa2eab16a5c7217b6dd1e54bb22edb72822824))
* **render:** a column its table can do without squeezes no other ([eb820bf](https://github.com/this-is-tobi/rta/commit/eb820bf333784b33a74565ba56510c86670f62dc))

## [0.99.0](https://github.com/this-is-tobi/rta/compare/v0.98.0...v0.99.0) (2026-12-31)


### ⚠ BREAKING CHANGES

* **plugin:** a plugin built on an rta SDK older than 0.98.0 does not run any more. Run `rta plugin index update` and then `rta plugin upgrade --all` to install the newer builds. One you build yourself needs rta v0.98.0 or later in its go.mod.

### Bug Fixes

* **cli:** a closed terminal window stops rta and leaves nothing behind ([aef21c0](https://github.com/this-is-tobi/rta/commit/aef21c0fe9fc5af97f5c173e42b301538f37ba96))
* **cli:** a command that ends with its last write answers for itself ([5c14eb5](https://github.com/this-is-tobi/rta/commit/5c14eb57846b4175ff4b2cbd5f8574de9a365260))
* **cli:** an exit does not wait for good for its last words to be read ([74b2672](https://github.com/this-is-tobi/rta/commit/74b2672462f9f587ac157e947802fcddda92e61b))
* **cli:** the quit key leaves nothing behind either ([26e1747](https://github.com/this-is-tobi/rta/commit/26e174761a2084fd21afea26ebf891a77ea817e3))
* **kv:** a program is not started once rta was asked to stop ([b7f0185](https://github.com/this-is-tobi/rta/commit/b7f01859672f35e53d252e85af7195b4fd5c34e9))
* **kv:** no editor is opened once rta was asked to stop ([b194f9e](https://github.com/this-is-tobi/rta/commit/b194f9ec26783993809309e83b714c840cf3d740))
* **mcp:** a server whose answers nobody reads ends as at a stop ([db69011](https://github.com/this-is-tobi/rta/commit/db69011f12dc94c635822d642cf1a93cf0b1a52b))
* **plugin:** a forward stays until a stopped call is done with it ([5846412](https://github.com/this-is-tobi/rta/commit/5846412ebfb793f0a2a04ebec536d1fb366be052))
* **plugin:** a host that is closing starts no plugin any more ([bcf9074](https://github.com/this-is-tobi/rta/commit/bcf907400316415ddc7bd6a19c742f93dc2d8914))
* **plugin:** a refusal knows a connection that was typed for the call ([297a6ba](https://github.com/this-is-tobi/rta/commit/297a6ba1ad5f8f0832fa1bb72fee9861789bc28d))
* **plugin:** a stopped call has longer to stop what it began ([685aced](https://github.com/this-is-tobi/rta/commit/685acedfdf5d047d5a9f5d8dd6f805f36e7f551b))
* **plugin:** doctor starts each plugin, and an install the build it is given ([cddb90b](https://github.com/this-is-tobi/rta/commit/cddb90bb90c92339c3b7fc57a265d9e27bec7cce))
* **plugin:** what stops several plugins of a sweep is said once, with their names ([af2411e](https://github.com/this-is-tobi/rta/commit/af2411eea1bbfcc6a9502a67cedcdb91c9316996))
* **release:** an archive holds the whole guide, and the notices with it ([dbff3b0](https://github.com/this-is-tobi/rta/commit/dbff3b0b4ac062a56caafd011f0872c43e45ebde))
* **sdk:** no client in a plugin goes past a proxy that does not read ([54de2e0](https://github.com/this-is-tobi/rta/commit/54de2e0fcd1504a924b4f2e8ce5003830edde062))


### Performance Improvements

* **cli:** the version is printed without reading the plugins ([9cc3df1](https://github.com/this-is-tobi/rta/commit/9cc3df1b04147472cc1750467422e0af99669f65))
* **plugin:** an upgrade downloads only what has changed ([f2c6653](https://github.com/this-is-tobi/rta/commit/f2c665343d6131a6e4d42732ca450370bdf16c7c))


### Code Refactoring

* **plugin:** rta speaks one way to its plugins ([9ba8c8e](https://github.com/this-is-tobi/rta/commit/9ba8c8eb2ee1825fc59b1c9cc745fad8bc53c11a))


### Dependencies

* no tag for a tracing that is not in the binary any more ([62250ee](https://github.com/this-is-tobi/rta/commit/62250ee08efb1bd7d1e0ee77a001fce171022902))

## [0.98.0](https://github.com/this-is-tobi/rta/compare/v0.97.0...v0.98.0) (2026-12-31)


### Features

* **plugin:** a plugin is handed its connection and carries no gRPC ([a7702b1](https://github.com/this-is-tobi/rta/commit/a7702b1facbbe5bca484bc1c3063443fe93f8573))


### Bug Fixes

* **plugin:** a plugin on macOS opens no app and no page in the browser ([c8a74c4](https://github.com/this-is-tobi/rta/commit/c8a74c4e8158f61516bd3e79c9d7c4c7315d957b))
* **plugin:** a plugin that is a script for Node starts on macOS ([265ccef](https://github.com/this-is-tobi/rta/commit/265ccef735bb4b1b8c0f6c9bef4f869fe82790e8))


### Code Refactoring

* **plugin:** calls to a plugin as frames over a pair of sockets ([19be16d](https://github.com/this-is-tobi/rta/commit/19be16daee4a76a43ccde37a5d3f41706b967ddc))

## [0.97.0](https://github.com/this-is-tobi/rta/compare/v0.96.0...v0.97.0) (2026-12-31)


### Features

* **plugin:** an upgrade clears the builds from before the one it replaces ([64eb959](https://github.com/this-is-tobi/rta/commit/64eb959b700db8bc1904511b86acb738ffec539d))


### Bug Fixes

* **mcp:** an open server is on the list again after the machine slept ([3b37729](https://github.com/this-is-tobi/rta/commit/3b37729738083836559d2f2ed854c4b795434f61))
* **plugin:** a plugin that locks its own files cannot hang rta ([275e736](https://github.com/this-is-tobi/rta/commit/275e736f34307754ed3ca05c421da93c1ac8411e))
* **plugin:** one build that cannot be removed does not keep the others ([ac33563](https://github.com/this-is-tobi/rta/commit/ac3356387442e8fd36bd805717dcbe9557c7d8a3))
* **plugin:** the record of approvals is never written larger than rta reads ([243c7e3](https://github.com/this-is-tobi/rta/commit/243c7e3be1504930103215bd0bb84f70c3635cbc))

## [0.96.0](https://github.com/this-is-tobi/rta/compare/v0.95.0...v0.96.0) (2026-12-30)


### Features

* **http:** http watch says which of a list of sites are up ([277f2d7](https://github.com/this-is-tobi/rta/commit/277f2d73401bb035eb341e52140137c6433a24fb))
* **tui:** a dashboard tile can ask for its inputs on enter ([1fd2c95](https://github.com/this-is-tobi/rta/commit/1fd2c951b558ddab53ae321d110e35a074e17dc2))
* **tui:** tiles fold evenly on a narrower terminal, and fill the blank under them ([d956eae](https://github.com/this-is-tobi/rta/commit/d956eae56b8c2cdea31d968fdc084c4ffdf9937b))


### Bug Fixes

* **cert:** cert expiry asks a host that is listed twice once ([a16fd7d](https://github.com/this-is-tobi/rta/commit/a16fd7d9bf90ed41d9e1493f3a69771a54e1f021))
* **http:** a connection made with --local-network is not reused by a call without it ([7f57f13](https://github.com/this-is-tobi/rta/commit/7f57f13743da8b38f6e2d5802c240b44b91de149))
* **mcp:** a refusal does not read a record of the operator's configuration back to the agent ([bfb0a57](https://github.com/this-is-tobi/rta/commit/bfb0a57fcd3ab2c1cfeff88d137919f22466f5ac))
* **tui:** the head of a tile says what is wrong and not how many there are ([2b41049](https://github.com/this-is-tobi/rta/commit/2b4104969748b0676281eb9211d31b1bf2f6d0db))

## [0.95.0](https://github.com/this-is-tobi/rta/compare/v0.94.0...v0.95.0) (2026-12-30)


### Features

* **cli:** a command that takes a while says that it is still running ([cf7f66b](https://github.com/this-is-tobi/rta/commit/cf7f66b69bb485faaba0dc1158645bc031b3df3a))
* **cli:** installing and upgrading plugins says that it is still running ([caf2aaa](https://github.com/this-is-tobi/rta/commit/caf2aaa6c4509bec4bbafd58fbc21f6f2b52b509))


### Bug Fixes

* **cli:** a read stopped with ctrl-c says cancelled ([63dc06b](https://github.com/this-is-tobi/rta/commit/63dc06bb7fa116c3f1ae5be2dd1d67d405994f70))
* **cli:** a target that ctrl-c stopped is said to be stopped, not failed ([7522efa](https://github.com/this-is-tobi/rta/commit/7522efa79969072a1a436a0180a5202721f0dea7))
* **http:** an address that a proxy may read as another one is refused ([5b3b914](https://github.com/this-is-tobi/rta/commit/5b3b914f40db813442aa2a4c420f3d3f5c3b88aa))
* **http:** what a server says is quoted in a refusal, and no more of it than a line ([67e8b34](https://github.com/this-is-tobi/rta/commit/67e8b34db5dfae3b74f1e2fd98ba8702226e3324))
* **image:** a call closes its connections as it ends ([8d1acac](https://github.com/this-is-tobi/rta/commit/8d1acace9e55b2bb8800ed5a93186d9fee5bc623))
* **image:** what an image says of itself stays on the line of its key ([cf3b9c3](https://github.com/this-is-tobi/rta/commit/cf3b9c3badabd2b6d861ce46b62f03e794b62715))
* **kv:** ctrl-c at the question a new store asks is heard at once ([7767fe8](https://github.com/this-is-tobi/rta/commit/7767fe870bf28dbd540ae1d9b3408b166e7800b8))
* **plugin:** a call's connections are closed ten seconds after its last request ([b70b78c](https://github.com/this-is-tobi/rta/commit/b70b78c0ef5797942c99e87a0b62b5e49e5bd082))
* **plugin:** two first calls to one server both reach it ([a4cdb56](https://github.com/this-is-tobi/rta/commit/a4cdb5632329622e395b4edb432350a3331a0e57))
* rta removes old files of its own, and only those ([d1c48e5](https://github.com/this-is-tobi/rta/commit/d1c48e5ee9e905548f5ad40c53789483e12577af))
* **tui:** a slow tile does not open on what another build or login said ([22edd7d](https://github.com/this-is-tobi/rta/commit/22edd7d36ba02b8513a0516d573c4c95d874bcbc))


### Performance Improvements

* **cli:** a read of several targets asks them at the same time ([b05ce9d](https://github.com/this-is-tobi/rta/commit/b05ce9d46b7bed7c76413b04114b6cd2d3c793cd))

## [0.94.0](https://github.com/this-is-tobi/rta/compare/v0.93.0...v0.94.0) (2026-12-30)


### Features

* **plugin:** a plugin without its access says how to give it ([693d5c2](https://github.com/this-is-tobi/rta/commit/693d5c2e6faf867d76b2d9a616a476681aa485c3))
* **profile:** a read that names no scope reaches what the profile lists ([f647bc6](https://github.com/this-is-tobi/rta/commit/f647bc6b020f1ca84f8418748c8e4d3764eed989))
* **tui:** a slow tile opens on what it said last ([6f608ac](https://github.com/this-is-tobi/rta/commit/6f608accad4545b9e063564c135d2288e6224dad))
* **tui:** a tile says what its entry asks about ([f42b990](https://github.com/this-is-tobi/rta/commit/f42b990ccf045f01e83027a1d191ad7a3696fb09))
* **tui:** a tile that is cut names what is wrong under the cut ([416dcdc](https://github.com/this-is-tobi/rta/commit/416dcdc4f6eb8d1204dc44996dc5acbe5e0d9557))
* **tui:** a tile with room to spare says that every row is well ([908949f](https://github.com/this-is-tobi/rta/commit/908949fe389ebdf4347c776ed04fc4361478883c))
* **tui:** the reports made for a dashboard have a name on it ([44903ed](https://github.com/this-is-tobi/rta/commit/44903ed061dc324fa7c125a1fce121bc6e2a1212))
* **tui:** tiles that share a name on the strip say which one it is ([05b363d](https://github.com/this-is-tobi/rta/commit/05b363d5106ec5d635dd67fe7e2565fa9eee59ac))
* **tui:** what was read signed out offers to act with the login gh or glab holds ([bea36c2](https://github.com/this-is-tobi/rta/commit/bea36c2efe8c73d88fcff3438e4a0ddd298f255f))


### Bug Fixes

* **config:** a check of several files that finds nothing says so in good English ([571a028](https://github.com/this-is-tobi/rta/commit/571a02822c99fcb9d518d6922c53a1cfa0f06012))
* **login:** a call that is over already starts nothing ([2ad99ca](https://github.com/this-is-tobi/rta/commit/2ad99ca9e3b5916ecfbb928196b03b7eaf610c11))
* **plugin:** the receipt of an install names the login the plugin can act with ([d788ac6](https://github.com/this-is-tobi/rta/commit/d788ac6348f4c74dfca910dab1a78ac5a9209e69))
* **profile:** a switched-on profile that is gone stops the calls it would have changed ([70f7542](https://github.com/this-is-tobi/rta/commit/70f754285c5df65164eca9fb3cff11feb94cb0c3))
* **tui:** a narrow tile says its repository without the word repo, and keeps its title ([3c80f15](https://github.com/this-is-tobi/rta/commit/3c80f159bc35c7aa6131e24d3583bbd165edc0d3))


### Code Refactoring

* **login:** what a yes to a login writes is one thing, for any screen that asks ([08275da](https://github.com/this-is-tobi/rta/commit/08275da8a517dddfa79ea1d0310b07c6498f9791))

## [0.93.0](https://github.com/this-is-tobi/rta/compare/v0.92.0...v0.93.0) (2026-12-30)


### Features

* **cli:** rta login says what a login gives, asks, and writes the line ([12c74d6](https://github.com/this-is-tobi/rta/commit/12c74d69c8b32a38e5a93592a660340e1079d4fb))
* **cli:** rta logout takes back what rta login turned on ([1f68814](https://github.com/this-is-tobi/rta/commit/1f68814a6fc9234229eecbc297bb5cddc2198bae))
* **config:** a logins block says which servers a plugin may use a login on ([a0d74c7](https://github.com/this-is-tobi/rta/commit/a0d74c74e335db8424131daaf1302b2922ba4dee))
* **git:** enter on a branch opens its history ([f36b7df](https://github.com/this-is-tobi/rta/commit/f36b7df3f96b8dd5a0539940a133a7de8f53b55a))
* **git:** git.log and git.diff take a range ([541a9a7](https://github.com/this-is-tobi/rta/commit/541a9a7e9917975cab5fa88be1db91a62a1e0a5c))
* **login:** a person's call acts with the login they agreed to ([b5c786d](https://github.com/this-is-tobi/rta/commit/b5c786d1852a90b000f948ce8891074255850ffc))
* **login:** ask gh and glab for the login they already hold ([db184e6](https://github.com/this-is-tobi/rta/commit/db184e6f4e7465971b691446f170c6d3fe3501cf))
* **plugin:** a key can be for an optional flag, and leave an input with its page ([9000d8d](https://github.com/this-is-tobi/rta/commit/9000d8d512b6b65c7ba10404193b52e64e989b83))
* **plugin:** argocd is one of the official plugins ([9899ea3](https://github.com/this-is-tobi/rta/commit/9899ea3036d63518ab7397b909ee439fb4e7a4c1))
* **plugin:** the key | is the shell's, and no action of a plugin may bind it ([0937f98](https://github.com/this-is-tobi/rta/commit/0937f988b398b82e39d143af4477330440d9189f))
* **profile:** login:gh and login:glab name a program's login as the credential ([da3e273](https://github.com/this-is-tobi/rta/commit/da3e27370c12d4c89a36e83912f3ceca87b489f7))
* **tui:** what a key of a row opens stands beside its list ([9102df5](https://github.com/this-is-tobi/rta/commit/9102df519e1b733886950aa8649d5d7ad993068b))


### Bug Fixes

* **cli:** an exit waits for what the command left at work ([43416be](https://github.com/this-is-tobi/rta/commit/43416be93fba13614b0415b96aa2ae15edfc7053))
* **cli:** explain says where a command is described ([d913fd9](https://github.com/this-is-tobi/rta/commit/d913fd9c80bb42606d01d90dbfa6633fa1d0d57e))
* **cli:** the help of a command lists the flags of its connection apart ([fba7036](https://github.com/this-is-tobi/rta/commit/fba7036260269889edc037625f04f9849d48cf9e))
* **git:** a name and the log of a path are read as git reads them ([4ae83b8](https://github.com/this-is-tobi/rta/commit/4ae83b80b346609b42b791074a1ab59308d68ab1))
* **plugin:** a refusal for want of a credential names each place one can come from ([5265e14](https://github.com/this-is-tobi/rta/commit/5265e1430b3ac0ab1b236371ad394812d528910e))
* **plugin:** an upgrade of every plugin says which copy of the index it read ([c456ef2](https://github.com/this-is-tobi/rta/commit/c456ef254e195a889147c715863b7b9f2f6a650f))


### Code Refactoring

* **tui:** what a person has of one answer is one struct ([690c195](https://github.com/this-is-tobi/rta/commit/690c195631fdaa23013c2ac1cebc89fdde31c7f9))

## [0.92.0](https://github.com/this-is-tobi/rta/compare/v0.91.0...v0.92.0) (2026-12-29)


### Features

* **audit:** a go.mod is checked for the standard library too ([7d3957d](https://github.com/this-is-tobi/rta/commit/7d3957d006d23f9649e3cf2f4939f6c4e0890613))
* **codec:** codec data writes one part of a document, and a value bare ([02161ad](https://github.com/this-is-tobi/rta/commit/02161ad3649ecfa96553ed1d66f645bc7e6ec6bb))
* **git:** a partial clone is read for what it holds ([1e03c9f](https://github.com/this-is-tobi/rta/commit/1e03c9f4daed2a409eee0c474ae8f7dc1703c765))
* **git:** a sparse index is read ([cc65355](https://github.com/this-is-tobi/rta/commit/cc65355a100a295e757478dae8684a79099621dc))
* **http:** get picks one value out of a JSON answer ([253482f](https://github.com/this-is-tobi/rta/commit/253482f3f8d568d317d946636a2a7685965c1a40))
* **image:** what an image is and which tags it has, from its registry ([67daadd](https://github.com/this-is-tobi/rta/commit/67daadd9f7843182b05bf4db152c35e4f68cd3b0))
* **net:** when a domain ends, and who it is registered with ([75bc182](https://github.com/this-is-tobi/rta/commit/75bc182e9b51a112f6fb25bde0c45041937d3194))
* **plugin:** an upgrade names what you wrote of a capability that is gone ([f09e081](https://github.com/this-is-tobi/rta/commit/f09e081d202e6e5df26c51c7291ea51913daec52))
* **sys:** ps says whose a process is and since when it runs ([cb5ada5](https://github.com/this-is-tobi/rta/commit/cb5ada5646dd0e97a8436da8b6a4d46c2fd19010))


### Bug Fixes

* **audit:** a domain with no record is there, unless a nameserver says it is not ([6c09eb8](https://github.com/this-is-tobi/rta/commit/6c09eb80046f93d84df9d536793f1fdc1ea85828))
* **audit:** a package-lock.json of version 1 says what requires a package ([a69e471](https://github.com/this-is-tobi/rta/commit/a69e471a8aeabf02475eb08cb18beb45aa39182a))
* **audit:** a package's name is one word of the command to paste ([ad6dc4b](https://github.com/this-is-tobi/rta/commit/ad6dc4b758f6f2238a21ba7a2db46349a49ae824))
* **audit:** a project of ranges only is told which they are ([e400157](https://github.com/this-is-tobi/rta/commit/e4001578b2f74e283faab9d3eb7d987e940a7b5c))
* **audit:** an alias that several advisories share is asked for once ([c1eea5d](https://github.com/this-is-tobi/rta/commit/c1eea5d8dcb95b1f2f5a5d6d76d1144385153238))
* **audit:** cargo is asked about each version of a crate by its own ([f7007f5](https://github.com/this-is-tobi/rta/commit/f7007f5c05057cbed2a1765f2263f88408d9391a))
* **audit:** name a certificate signature Go has no name for and fail MD2 ([d6d1917](https://github.com/this-is-tobi/rta/commit/d6d1917f5e87ce38fb08b1c4b657ae4363157cbb))
* **audit:** what a group or an extra of a uv.lock lists is counted ([450ad24](https://github.com/this-is-tobi/rta/commit/450ad24efe2d8d3a9870a376219d836673370713))
* **cert:** name the attributes of a subject as openssl does and escape control characters ([6e8a264](https://github.com/this-is-tobi/rta/commit/6e8a26481e7ba42fa1824db3d7c17d057f0a19cf))
* **cert:** no name in a certificate begins a line of the card to trust it by ([d69b265](https://github.com/this-is-tobi/rta/commit/d69b265f5f5ea8e8ccec6e790c390792de12713f))
* **codec:** name the certificate of a key as cert inspect does ([45864d7](https://github.com/this-is-tobi/rta/commit/45864d7c4605a785db7c4cd14af4d6d38f185c8a))
* **codec:** say that a token date in milliseconds is not in seconds ([3bb8443](https://github.com/this-is-tobi/rta/commit/3bb8443831551261074478a43bfc10a93d6977b0))
* **fs:** the size beside a checksum is what was hashed ([3e31152](https://github.com/this-is-tobi/rta/commit/3e311522c98f97c7f40539183e828979b4a170e4))
* **git:** a branch whose file holds no commit is not read as it was ([5a995c9](https://github.com/this-is-tobi/rta/commit/5a995c902867d6cfd3377c72845ba94cd312f450))
* **git:** a repack while a repository is read loses nothing of it ([aaa605e](https://github.com/this-is-tobi/rta/commit/aaa605e4e448fad0e5dafd0cf17df09279d693db))
* **git:** an index that git wrote without its checksum is read ([4cbb5b5](https://github.com/this-is-tobi/rta/commit/4cbb5b5bf4013aa587cb072da0998eeca6c8c5e6))
* **git:** config that git reads is read, and as git reads it ([4fe26cf](https://github.com/this-is-tobi/rta/commit/4fe26cfe15a7fe99321683f8727341e033bbddf7))
* **git:** nothing of the git directory is in a status or a diff ([5a126f7](https://github.com/this-is-tobi/rta/commit/5a126f747f575c136edcfb54b6994e78f387222f))
* **git:** one odd file, name or ref no longer fails the reading of a repository ([914c7cd](https://github.com/this-is-tobi/rta/commit/914c7cdad47f6f42e1ee0587ee4d9946ae7a3b96))
* **grant:** a name that is gone is answered with what does its work ([f4fb1e5](https://github.com/this-is-tobi/rta/commit/f4fb1e5e49f57520e3c1f94d95fddaea96c4dab6))
* **image:** say which image, build and page of tags an answer is about ([8b611ee](https://github.com/this-is-tobi/rta/commit/8b611ee031c9716e61601d75dcd20c18f668477a))
* **keys:** refuse a dash as the path of a new key ([f9791a1](https://github.com/this-is-tobi/rta/commit/f9791a1e344a1ea72bddbcb7ae5584f1e688b8e7))
* **net:** a CNAME is the record of the name asked ([67537d1](https://github.com/this-is-tobi/rta/commit/67537d1966a996fce35383fdd7a4490b21e86904))
* **net:** a dot inside a label of a DNS answer is read ([f0b3d41](https://github.com/this-is-tobi/rta/commit/f0b3d41c20b0956df829211818d917c415ae77f9))
* **plugin:** a registry that limits anonymous reads is said to ([1ea97d3](https://github.com/this-is-tobi/rta/commit/1ea97d37359fb102829cf1338a704f5eedeef6e8))
* **render:** a value's own line break begins no field in a pipe ([877db22](https://github.com/this-is-tobi/rta/commit/877db22b4d9ed34394b2f00134c7a02fa8a68352))
* **time:** read an offset written without its colon or as hours alone ([5bdb8e7](https://github.com/this-is-tobi/rta/commit/5bdb8e7eda0b1d0376bccc61b15c54c5e0fad951))
* **yaml:** a tag or an anchor with nothing after it is read wherever it stands ([7ff23eb](https://github.com/this-is-tobi/rta/commit/7ff23ebb51b6288c090cff1e9c781a6362d459c4))


### Performance Improvements

* **git:** a diff over MCP looks for rta's own state once, not once per file ([eef9bfd](https://github.com/this-is-tobi/rta/commit/eef9bfdca13022d35e4ecab51bdaa8c9f229f991))


### Code Refactoring

* **http:** the guard on where a call connects is a package ([adb98c4](https://github.com/this-is-tobi/rta/commit/adb98c4145af4c7a68f6313bb357b41cbcf517ea))
* **http:** what to do about a request without an answer is shared ([9990c49](https://github.com/this-is-tobi/rta/commit/9990c49308445493fdece720b6a6056639be1a52))
* **pkg:** the order of versions is a package ([086b536](https://github.com/this-is-tobi/rta/commit/086b5368ae9d0a3b7729a3c4c100b25e560d4377))
* **plugin:** what reads from a registry is a package ([3cf10b9](https://github.com/this-is-tobi/rta/commit/3cf10b90a74e8b568d8ae8f6fcf63a798710f3fe))

## [0.91.0](https://github.com/this-is-tobi/rta/compare/v0.90.0...v0.91.0) (2026-12-29)


### ⚠ BREAKING CHANGES

* **lock:** over the operator channel, lock rm lifts a lock on an operator only through the server that placed it, and no longer one that was placed at the terminal or through another server. An rta older than this on the same account does not take a lock file with such a lock in it for its own: a server that is running keeps to the locks it last read, and one that is started refuses every call, until it is upgraded or this version lifts the lock.

### Features

* **cli:** a cell with nothing in it is drawn as a dash ([9d7cc6b](https://github.com/this-is-tobi/rta/commit/9d7cc6b06c019d6bfe57cb64cd05fa0ac02f222d))
* **net:** net.dns gives each record's TTL, and asks for SOA and CAA records ([3d4d061](https://github.com/this-is-tobi/rta/commit/3d4d06119cbfd4fcd74f53ba26193841080efd51))
* **sdk:** the plugin tests note a dash that a source writes for nothing ([2acf0c2](https://github.com/this-is-tobi/rta/commit/2acf0c2b440c1c1fe5ae564233eb1ed14f6f1d2d))


### Bug Fixes

* an empty cell is empty to a program ([a29e462](https://github.com/this-is-tobi/rta/commit/a29e462f8117e49fb46c80a1a425ea9edecac86c))
* **audit:** a content security policy is graded on what it lets a page do ([cf72943](https://github.com/this-is-tobi/rta/commit/cf72943e1a27b31b4e43f0cd6477da7128ba90ca))
* **audit:** a copy of a package is attributed to what resolves to it ([e9690f7](https://github.com/this-is-tobi/rta/commit/e9690f778024f174888d315a19b727a9bf94dfad))
* **audit:** audit.mail asks for the domain's own names, and says when a lookup failed ([6243ccf](https://github.com/this-is-tobi/rta/commit/6243ccfa91ae0e1be9af538ff7e00ca89fd4fbd6))
* **cert:** a name is shown whole, and a kind of key Go does not parse by its name ([881e75f](https://github.com/this-is-tobi/rta/commit/881e75f26cc5e535edd4b88877963ba327fc95f4))
* **cert:** a PEM file that starts with a byte order mark is read ([b9fa275](https://github.com/this-is-tobi/rta/commit/b9fa27588b4afb7e72e6bb5ea4301621ed0aa191))
* **cert:** the leaf of a file is found by its certificates and not by its place ([b47b5e6](https://github.com/this-is-tobi/rta/commit/b47b5e66beaf410e3ea8e40ffdb0c00a35de45eb))
* **cli:** a dash given for the pipe is refused, and never taken for the value ([85cc180](https://github.com/this-is-tobi/rta/commit/85cc18046f10a06b4d2880bbedc8dd5d7628e4e3))
* **cli:** a refusal asks what was meant in its hint, and a missing file is said in one sentence ([533d687](https://github.com/this-is-tobi/rta/commit/533d687a166ad56055f531bcdcf13d94b69a27f0))
* **cli:** a secret is not written to a file called - ([646979f](https://github.com/this-is-tobi/rta/commit/646979fe56b55a0521f84b8a739dd165bfb9bdc3))
* **cli:** a time or a due date a flag cannot take exits 2 and says what it takes ([465a0ff](https://github.com/this-is-tobi/rta/commit/465a0fff50845e5c4c4f05e72b9eb5e8e7013e83))
* **cli:** completion offers file names only where a path is taken ([bdc5d8e](https://github.com/this-is-tobi/rta/commit/bdc5d8e735fd7df649f9d0cd0faf4ab9c42abf06))
* **codec:** the name of a file is not converted in place of the file ([d32fff3](https://github.com/this-is-tobi/rta/commit/d32fff382a269a6de639d540bbd99cb0d9da9fea))
* **config:** a key written twice is told what to do for the key it is ([9a202f0](https://github.com/this-is-tobi/rta/commit/9a202f05cad7670f1a20470d1102636b3f2645ab))
* **config:** a value of the wrong kind is said by its key and what the key takes ([8256079](https://github.com/this-is-tobi/rta/commit/825607912663153ffa3abbdfaee65a70b99adf49))
* **config:** the help of `config set` lists every key, and a block is refused with its own ([e8941a6](https://github.com/this-is-tobi/rta/commit/e8941a65f8aedaea72fcc7b6679efc284726044c))
* **grant:** a grant issued over a standing one says what it replaces ([bf86262](https://github.com/this-is-tobi/rta/commit/bf86262fe09c9e4d5fdbd02d2a6aee95a1c9b174))
* **grant:** a revoke or a renewal of what nobody holds is a failure ([b8cc5b2](https://github.com/this-is-tobi/rta/commit/b8cc5b2b68c3d92ab7edceb8bff5c3133703edb8))
* **grant:** a revoke that matches nothing says what still stands ([f75f977](https://github.com/this-is-tobi/rta/commit/f75f977323bda480220e6f8e231b2e55c495f4ab))
* **http:** the status card names a code as RFC 9110 does ([3e55149](https://github.com/this-is-tobi/rta/commit/3e55149e06740070b8bddaa914b983c2dd6ffed3))
* **kv:** a removed key is named as removed wherever it is looked for ([3fadee6](https://github.com/this-is-tobi/rta/commit/3fadee6c9265d4a97280fc6a1a95b042da5dc763))
* **kv:** the receipt of kv rm says that the key is kept, and what --purge does now ([3450b7b](https://github.com/this-is-tobi/rta/commit/3450b7b6d90bd79fb6361e2f9866816253ff54f0))
* **lock:** a key that is locked while its call waits changes no lock ([e2b11e5](https://github.com/this-is-tobi/rta/commit/e2b11e5fc40795edf5d0248137875b9b4c3c37fb))
* **lock:** a lock placed on an operator through a server holds the key ([554aae3](https://github.com/this-is-tobi/rta/commit/554aae36c1f7074f498a1855498cef17c019acd6))
* **lock:** a lock stands against an operator of another server ([f1afaae](https://github.com/this-is-tobi/rta/commit/f1afaae7b34a2d737ba53cbe62707356fd4e818b))
* **lock:** an unlock of what is not locked is a failure ([e3a2536](https://github.com/this-is-tobi/rta/commit/e3a2536cd11dcf50adef73fd4b537b156d3a5963))
* **lock:** locks on credentials cannot fill the lock file ([a5615e7](https://github.com/this-is-tobi/rta/commit/a5615e74c81a8a2ac1eb7084678f43c6adf55a0c))
* **mcp:** a client that never says it is ready is recorded at its first call ([cd6654c](https://github.com/this-is-tobi/rta/commit/cd6654c41c9dd922ea60cddbaa6f2f26eb260c65))
* **mcp:** a refused caller writes no more than a line of the log ([44a365f](https://github.com/this-is-tobi/rta/commit/44a365f90b0d43b1f165503258178f97ca4e03c8))
* **mcp:** a rejected token writes one line of the log ([eec3e49](https://github.com/this-is-tobi/rta/commit/eec3e49c37de3696691eff20234f607bfc9540db))
* **mcp:** a request for the identity provider's keys ends ([ed6f785](https://github.com/this-is-tobi/rta/commit/ed6f785e75f7ccc25f643e9fda43c93bc7eace3a))
* **mcp:** an agent is given the end of a log and not its beginning ([354af3f](https://github.com/this-is-tobi/rta/commit/354af3fcb6ed6ddad18c83f0bfe7046d7679dd2e))
* **mcp:** made-up tokens do not each cost the identity provider a request ([2706c21](https://github.com/this-is-tobi/rta/commit/2706c213d2fb5a4bf3a9e8d5bf9cb05bfc1bf26f))
* **mcp:** the verb an operator called is one short, quoted word of the log ([4fe40b8](https://github.com/this-is-tobi/rta/commit/4fe40b8cf988905853666072b94a3eb93cdc0f7d))
* **net:** net.dns asks the resolver that is named, and nothing else ([63b373f](https://github.com/this-is-tobi/rta/commit/63b373fd6885d2150df33674441374732f214f66))
* **time:** the short ISO spelling with an offset and git's own dates are read ([1d27ec6](https://github.com/this-is-tobi/rta/commit/1d27ec61df01f0ded4ce05256c873442a1cd423f))
* **tui:** an empty Grants or Secrets tile says which key begins ([e1004a8](https://github.com/this-is-tobi/rta/commit/e1004a899cb5377e8928900a2d87eca496e4dce9))
* **tui:** an empty list of keys names its key, and a box for a number says so ([c5cef6e](https://github.com/this-is-tobi/rta/commit/c5cef6e6ff65f4b32a3b69411c4c3e08e92cd20c))
* **tui:** every word of a call typed on one line is read, or refused ([dccc1e0](https://github.com/this-is-tobi/rta/commit/dccc1e0279779a1997b10a323923f6b86dcfba6b))
* **yaml:** a document is read as it is written ([356d469](https://github.com/this-is-tobi/rta/commit/356d469d4ae6fcfd6106ffb78d6c989ffc1e35c4))
* **yaml:** what is written reads the same to every program ([0fcce01](https://github.com/this-is-tobi/rta/commit/0fcce011cf860d969a50effd733f46a2078b51bd))

## [0.90.0](https://github.com/this-is-tobi/rta/compare/v0.89.0...v0.90.0) (2026-12-29)


### Features

* **agent:** rta agent watch answers a remote server's calls under one passphrase ([11e7597](https://github.com/this-is-tobi/rta/commit/11e7597abb311a3ac9fe2d2e1822d6fa411af334))
* **cli:** rta explain takes the words of a command as well as its ID ([2f0853e](https://github.com/this-is-tobi/rta/commit/2f0853efac4af0b12259e468b15daab526141083))


### Bug Fixes

* **agent:** a watch asks again about a call that one look had missed ([b1f29ce](https://github.com/this-is-tobi/rta/commit/b1f29ce5698e253c05397657e78e0634da763a40))
* **agent:** a watch does not ask again on a look from before the answer ([32efd23](https://github.com/this-is-tobi/rta/commit/32efd232c2091c6b9333801f71d430bc968ffccc))
* **agent:** no value of a call begins a line of the card that asks about it ([86d0a5d](https://github.com/this-is-tobi/rta/commit/86d0a5d3cb5fea12e088a0969936935c9bbe64d0))
* **audit:** the version a dependency is told to move to ends every advisory of its grade ([ffd0a09](https://github.com/this-is-tobi/rta/commit/ffd0a0931dc5d6bcf6e1a9d4eb2da0e0c37d4c2f))
* **cert:** a certificate that ends in 9999 is said to have the days it has ([cf75c25](https://github.com/this-is-tobi/rta/commit/cf75c25b1cb0a93a07b52691299e25303b94997e))
* **cli:** a text going to a pipe keeps the line breaks it ends with ([b783e0e](https://github.com/this-is-tobi/rta/commit/b783e0e57f4f444a1ba8391a63dd4b81e9190cfd))
* **codec:** a key given as the name of its file is answered with how to give its text ([5791f7c](https://github.com/this-is-tobi/rta/commit/5791f7c6fcc19c912aca5af3026a0a85d87a1b6b))
* **codec:** the infinities and the not-a-number of YAML stay what they are ([24050db](https://github.com/this-is-tobi/rta/commit/24050db5e6718b47ada9fa7c42a00a9f47b41bc0))
* **consent:** an answered call is not listed as waiting while it is taken away ([6cf0308](https://github.com/this-is-tobi/rta/commit/6cf03086215938d312e7b35805fe7075fb5eb3d3))
* **docker:** the full image takes the fixes Alpine has published since its base image ([76df8e0](https://github.com/this-is-tobi/rta/commit/76df8e0b8ed402422b64134494ddc64416c5591d))
* **eol:** a version is found with the v it is written with ([7211aaa](https://github.com/this-is-tobi/rta/commit/7211aaacf4bedddfa655c9b55800be6be46e9cf3))
* **git:** a .gitmodules that is staged and not on disk still says what to ignore ([1f26915](https://github.com/this-is-tobi/rta/commit/1f269154913b96d7f758bc33dafc69374824320c))
* **git:** a commit's diff names a file added with the content of two it deleted ([b4ef7b7](https://github.com/this-is-tobi/rta/commit/b4ef7b73ed8c2305c6fd3e181f219183210c16b1))
* **git:** a commit's diff names a file whose content is lost and shows the rest ([83be5e1](https://github.com/this-is-tobi/rta/commit/83be5e107141d1b925996d9d29ee3eb037d4eb37))
* **git:** a config of more sections than it can read in time is refused ([e58c19e](https://github.com/this-is-tobi/rta/commit/e58c19ebc8b6f03660f97807f5928f37c71ad233))
* **git:** a directory whose name holds a control character is refused by its name ([6ee119b](https://github.com/this-is-tobi/rta/commit/6ee119b952db38226569aae084ee4028b167521d))
* **git:** a file git was told not to look at is not listed ([a768092](https://github.com/this-is-tobi/rta/commit/a7680924be6563ab82c943263cd977c5f9e3efd9))
* **git:** a file is compared with its `$Id$` as git stores it ([dbbe2bd](https://github.com/this-is-tobi/rta/commit/dbbe2bdbacf8861ad9a21d9eef3d96ea03efdae8))
* **git:** a file is compared with its line endings as git stores them ([d5f7ebb](https://github.com/this-is-tobi/rta/commit/d5f7ebb3bb1b6b04e0d45d5da9628f4bc5c99d6a))
* **git:** a file is diffed as binary or as text where the driver it names says so ([eb588ec](https://github.com/this-is-tobi/rta/commit/eb588ec81cd89cb523f2642c7f31bc3e30b00ba8))
* **git:** a file its attributes call binary is diffed as one ([61f8a63](https://github.com/this-is-tobi/rta/commit/61f8a63cdd5a94b5c6a566c89223c07830f9bde5))
* **git:** a file kept in another encoding is compared in the UTF-8 git stores ([11c263a](https://github.com/this-is-tobi/rta/commit/11c263ab7df11a32cbfa53c977d08cbd51ce7f57))
* **git:** a file taken out of the index and kept is deleted and untracked ([9dc5962](https://github.com/this-is-tobi/rta/commit/9dc59626f8ee7828ed9dff7944d00087aeeb424c))
* **git:** a file that goes while a directory is listed takes no other with it ([acf971c](https://github.com/this-is-tobi/rta/commit/acf971c7d42ea4ee1d1a2c40ef3f5c86cf396a21))
* **git:** a lock beside a ref is not read as a branch ([140f551](https://github.com/this-is-tobi/rta/commit/140f55118fd23ac14469173e5015f222181d9244))
* **git:** a pack is read by whatever name git gave it ([ef7863d](https://github.com/this-is-tobi/rta/commit/ef7863d6433265dd6912e7fae46a4b344f2f057b))
* **git:** a repository inside another is compared as git compares it ([aeb3a3a](https://github.com/this-is-tobi/rta/commit/aeb3a3a74b264b09c16bb65fd632c30d6527420a))
* **git:** a repository that borrows objects from another one is said to be one ([0143a29](https://github.com/this-is-tobi/rta/commit/0143a293f205ce3ad1102643b8e6f03cdbb098c5))
* **git:** a repository that names more than a hundred alternates is refused ([a279340](https://github.com/this-is-tobi/rta/commit/a2793400a0ee59e0ca7fa535ff54af0e0a25ab71))
* **git:** a script that was moved and edited in one commit is followed as in git ([dddfd31](https://github.com/this-is-tobi/rta/commit/dddfd319a8a86954a1d64e9e43bb64579dc75648))
* **git:** a small repository does not take all the memory there is ([99bf8d9](https://github.com/this-is-tobi/rta/commit/99bf8d96fd30f37fd5e8fc0de95645368d9bb9c3))
* **git:** a small repository that describes millions of files is refused, not read whole ([45d19fe](https://github.com/this-is-tobi/rta/commit/45d19fe5b658f6afe23b303f7dd73fa6928395d0))
* **git:** a status goes into no directory that git ignores ([40474c0](https://github.com/this-is-tobi/rta/commit/40474c05f8736f769090b29bf0f022c4d36337a4))
* **git:** a submodule deeper than a status follows is said not to be compared ([b84a750](https://github.com/this-is-tobi/rta/commit/b84a750259fdbecae6cc871ec6935402279ce8e7))
* **git:** a submodule whose HEAD cannot be read is said not to be compared ([2c4691e](https://github.com/this-is-tobi/rta/commit/2c4691e0b22a1568b22eaf22ad6fcbe9f8f8ee87))
* **git:** an untracked directory that cannot be read is named, not a failure ([4093f3a](https://github.com/this-is-tobi/rta/commit/4093f3aa8f3b6a5127290a85416767b916248518))
* **git:** an untracked directory with a control character in its name is not to be `git mv`d ([7962164](https://github.com/this-is-tobi/rta/commit/796216481a256158e6289dbcae3bedc4f803d206))
* **git:** an untracked repository inside a checkout is one row, as in git ([4999b93](https://github.com/this-is-tobi/rta/commit/4999b934fd3c5fb1e9912eb0a29c3a2f2cbdde4f))
* **git:** attributes are read from the files outside the repository too ([2099d56](https://github.com/this-is-tobi/rta/commit/2099d563c72fc671461db66012477c76581222b7))
* **git:** git.blame goes on past a name that holds a control character ([8bd8050](https://github.com/this-is-tobi/rta/commit/8bd80500602d55a44de5eb703b9ce69adaf14d2f))
* **git:** git.blame names the version of a file the repository has lost ([9e216e6](https://github.com/this-is-tobi/rta/commit/9e216e6e4936ab64877ce640cd1e91754fb5d80e))
* **git:** git.blame says where a history ends instead of blaming past it ([7554145](https://github.com/this-is-tobi/rta/commit/75541451cfabd3b86d8a42cbc218486efb85b1a2))
* **git:** git.diff names what the repository has lost of HEAD, not a new file ([0c9292f](https://github.com/this-is-tobi/rta/commit/0c9292f5a825e7db97328b75d875db5c75e74d5a))
* **git:** git.diff of a file staged before the first commit no longer panics ([2cf774d](https://github.com/this-is-tobi/rta/commit/2cf774d933c25c970feab32e26084dc7f92f662e))
* **git:** git.diff shows a file where only the index has a submodule ([3265eb2](https://github.com/this-is-tobi/rta/commit/3265eb22e28ac3909209a5fd5b7e70e3bf33706a))
* **git:** git.diff shows a mode staged by hand where core.fileMode is off ([d1bf11b](https://github.com/this-is-tobi/rta/commit/d1bf11b047acb903eda59a7cb3c9561d91940ef3))
* **git:** git.diff shows a submodule with no checkout as the index has it ([975be98](https://github.com/this-is-tobi/rta/commit/975be983b3723f660cdaa134b2f1f0ddc38dbf7f))
* **git:** git.diff shows the file that is in place of a submodule ([ba3deed](https://github.com/this-is-tobi/rta/commit/ba3deed761f9365ad1c41ae6c9cfe977e347ab87))
* **git:** git.log keeps the line it shows of a message, not the whole message ([77413f7](https://github.com/this-is-tobi/rta/commit/77413f77600b3928060be19eb713f8d1ea1586e8))
* **git:** git.status names a directory of HEAD the repository has lost ([275340f](https://github.com/this-is-tobi/rta/commit/275340fea3f7946fc182c422215ded80b489b806))
* **git:** git.status shows a submodule with no checkout as the index has it ([ba4ee29](https://github.com/this-is-tobi/rta/commit/ba4ee2909da71c54955703b83ae0e86a7a8babe3))
* **git:** how a path in a caller's config is reached is not looked at ([1cf078f](https://github.com/this-is-tobi/rta/commit/1cf078fa48bcff8207603df5db04404af5adb38e))
* **git:** how far two branches have gone ends where a shallow history does ([d40d6b7](https://github.com/this-is-tobi/rta/commit/d40d6b78d5767413401c1c36d2680d2ce95f001c))
* **git:** over MCP a path under `~user` does not tell whether the account exists ([02a3348](https://github.com/this-is-tobi/rta/commit/02a3348409d433edaa39364a88b8b98716e482c5))
* **git:** the diff of a commit names a directory the repository has lost ([b150154](https://github.com/this-is-tobi/rta/commit/b1501541e13e19b9f949e14ac96ff972a9b3a8c4))
* **git:** the execute bit is no change where git does not trust it ([0f12f6b](https://github.com/this-is-tobi/rta/commit/0f12f6bc0c23481f4d6425d6c3ed2d48f328c733))
* **git:** the indexes of a repository's packs are held to a bound ([89dc54d](https://github.com/this-is-tobi/rta/commit/89dc54df36edb2a106992751fbe62e981a6afb0f))
* **git:** the log of a shallow clone is the commits it holds ([9634c9f](https://github.com/this-is-tobi/rta/commit/9634c9fe5e9651a0f225bdb6d393f6ede5963742))
* **git:** the way out of a path with a control character is one that works ([1f276fe](https://github.com/this-is-tobi/rta/commit/1f276fe8d55d08696ef91f4edf10fb98f859f625))
* **git:** the way out of an untracked path with a control character is mv ([772eeb5](https://github.com/this-is-tobi/rta/commit/772eeb5fbefcaa072100008009f35a769ceb5440))
* **git:** what .gitmodules leaves out is read to the letter, as git reads it ([7dda585](https://github.com/this-is-tobi/rta/commit/7dda5852c5f933ff29d04e80e6a9fbdaee58cffc))
* **http:** a header given is sent as it is given, or refused ([42807d3](https://github.com/this-is-tobi/rta/commit/42807d382c21495dc3aaad91c84889936a3c0400))
* **http:** a space in the query of a URL is encoded as one in its path is ([1d64eae](https://github.com/this-is-tobi/rta/commit/1d64eaeffa0e0e57f2912f56f8ba0072a03356b9))
* **keys:** the words of a backup are taken in any case ([00c75c9](https://github.com/this-is-tobi/rta/commit/00c75c9bd270357db18313790cbf93f2b148bc36))
* **kv:** a new store is not locked unasked to a key other accounts can read ([ec5a1b4](https://github.com/this-is-tobi/rta/commit/ec5a1b42a4e5a8e17339996ed3bdf1e8e654887f))
* **kv:** a store is not locked to a key the working directory brought ([aeb292e](https://github.com/this-is-tobi/rta/commit/aeb292ecf784bb548cc2ee9048350c85b51c1837))
* **kv:** a value that would not be printed as it is stored is refused, or shown with a warning ([0a1e22c](https://github.com/this-is-tobi/rta/commit/0a1e22c62b3fa1d65d364c65eb071fbd6981931e))
* **mcp:** a path of more names than any real one is refused at once ([4837a74](https://github.com/this-is-tobi/rta/commit/4837a7403f37eb759c5b94aade64d325e1f5555f))
* **mcp:** a refusal does not send a very long argument back whole ([f1cbaa3](https://github.com/this-is-tobi/rta/commit/f1cbaa3bc5b67678140270a6f24eab6b56dcc8f6))
* **mcp:** the server's log says once that an operator's key keeps reading ([16bbea3](https://github.com/this-is-tobi/rta/commit/16bbea3daf192790454db1cf27c5e73c3a81a4ea))
* **note:** a due date is its own day where the clocks go forward at midnight ([96669c8](https://github.com/this-is-tobi/rta/commit/96669c83dd92da8507ad426b6579e4015d3811ab))
* **operator:** the server list of a working directory is not read ([213ebe0](https://github.com/this-is-tobi/rta/commit/213ebe0453b0dbd24a584afda3bb71c5d63eb5ca))
* **paths:** where no home is named, ~ and HOME=. are not the working directory ([c261c0d](https://github.com/this-is-tobi/rta/commit/c261c0de5c18efbf5fceaf6c4b0fd3c6809bfc90))
* **pkg:** a package brew has pinned is said to be, and a read does not update brew ([9b9300d](https://github.com/this-is-tobi/rta/commit/9b9300d4b7a707ac16ecc5104343384eefc46faa))
* **pkg:** the look for a tool's name in an archive is bounded as its extraction is ([f7e59a0](https://github.com/this-is-tobi/rta/commit/f7e59a0a23f8ee7eae4a625634d227417bfcf38e))
* **plugin:** an archive is not inflated without end to reach the binary in it ([3aed039](https://github.com/this-is-tobi/rta/commit/3aed0390756d847381249b5d2c7eeb8c73d47e37))
* **plugin:** an artifact named by digest is the manifest that hashes to it ([762f963](https://github.com/this-is-tobi/rta/commit/762f963939212d530b3f32b1e5bd35ba4683332f))
* **pluginhost:** a declaration, a form and a completion are bounded as a call is ([bf53895](https://github.com/this-is-tobi/rta/commit/bf538959983f3edf43d613b63135f4148d0e965e))
* **pluginhost:** credentials stay denied to plugins where HOME is not set ([67c9109](https://github.com/this-is-tobi/rta/commit/67c9109ab384098125806ccf658d9d1d346d1bfb))
* **policy:** a link to a policy that is not there refuses, as a missing one does ([4dd7743](https://github.com/this-is-tobi/rta/commit/4dd774329a03cb5c2495a1922c72947b900dff9c))
* **sys:** a filesystem nothing can be written to is not graded by how full it is ([153e51a](https://github.com/this-is-tobi/rta/commit/153e51a424cbbca4044047a73b6a45ebe26803a3))
* **sys:** the fullest disk of the overview is one that can be written to ([8d4faad](https://github.com/this-is-tobi/rta/commit/8d4faad0c4a65b98068b9bdf822d03a43e33d701))
* **textclean:** a control character inside an escape sequence hides no text ([b7dcd88](https://github.com/this-is-tobi/rta/commit/b7dcd884aa5b4a3e0bb225d10706b6df590e841a))
* **time:** an epoch is read with its fraction ([83532e6](https://github.com/this-is-tobi/rta/commit/83532e6e371b75af2624fe1ef70d6bccdb910c00))
* **tui:** a list keeps its names and dates before the columns only the full page adds ([54119dd](https://github.com/this-is-tobi/rta/commit/54119ddc3a9ef565f72ad201ca78958cff22872c))


### Code Refactoring

* **notify:** a note that lasts as long as its question is the notifier's ([f49642b](https://github.com/this-is-tobi/rta/commit/f49642b9c7d92460eb084a287b60b0556658b943))


### Dependencies

* fuzzing goes on after a target that failed ([06f17fa](https://github.com/this-is-tobi/rta/commit/06f17fa8293f4d4c84ae22834682975bf0ca0cba))

## [0.89.0](https://github.com/this-is-tobi/rta/compare/v0.88.0...v0.89.0) (2026-12-28)


### ⚠ BREAKING CHANGES

* **plugin:** plugin.Service has no RedirectHint. Say what in your product sends a redirect in RedirectCause, as a clause with no full stop, and leave out what to point url at: the refusal says that itself, and URLForm says what url holds where the redirect does not. The last argument of RedirectRefusal.Refusal is such a clause too. It was a sentence that took the place of the address the refusal offers, and it now stands in front of it.
* **plugin:** these names are no longer in pkg/plugin: Remote, SetCheckout, CheckoutRemotes, AuthoredOpen, AuthoredClose, Forges, StripFrames, CheckRequired, CheckRequest, GuardInputs, Connection, Group, UntilAProfile, GrantNeedLine and DurationPattern. The field Group of an input stays. A plugin that used DurationPattern uses format.DurationPattern, and one whose tests called GuardInputs, CheckRequest or CheckRequired calls plugin.Missing and plugin.CheckInputs. The others were rta's own and have no replacement.

### Features

* **agent:** the usage page says what first prompts and pauses cost ([3a4fca5](https://github.com/this-is-tobi/rta/commit/3a4fca5b21897a4f07acd503e8d73529ddce3722))
* **plugin:** a client whose writes carry a credential follows a read and no write ([a7418ab](https://github.com/this-is-tobi/rta/commit/a7418abfc4a48ff2d1629858e5ac4fff9b07a3e0))
* **plugin:** a key can take half of its record from the page ([a3a2790](https://github.com/this-is-tobi/rta/commit/a3a2790fe6f87bce767d9b946ced1d4658d8cbf3))
* **plugin:** a server that refuses the client certificate says why ([96bbaa9](https://github.com/this-is-tobi/rta/commit/96bbaa918f73fe46096338300cb4b333f29e42f4))
* **plugin:** a Service says what its product's ports are beside a refused dial ([9717d3d](https://github.com/this-is-tobi/rta/commit/9717d3d7fe24f406901035c6c37afd49c6a3b9df))
* **usage:** the token totals say what conversations started with and sent again after a pause ([be83d44](https://github.com/this-is-tobi/rta/commit/be83d4478e8e4ae8c6791ce0d056451960ac044e))


### Bug Fixes

* **agent:** a refused answer names the calls that should have gone on ([40b4440](https://github.com/this-is-tobi/rta/commit/40b4440bdad99975ae9076554e50254e3743b27d))
* **agent:** an approval waits for the grants before it holds the queue ([88ecbc9](https://github.com/this-is-tobi/rta/commit/88ecbc9e160711de3158b3f90bd12e282b317676))
* **agent:** approve --ttl names the open servers on another build of rta ([71bedbb](https://github.com/this-is-tobi/rta/commit/71bedbb01fa8780728dbcb82bfce454ecc147f68))
* **consent:** a call that gets no place is refused without the lock of the queue ([c58b2d8](https://github.com/this-is-tobi/rta/commit/c58b2d8c53196bc95d47d0fd6b2aa0e6a2430325))
* **grant:** issuing a role names the open servers on another build of rta ([4136191](https://github.com/this-is-tobi/rta/commit/41361917ca3f6918ac20232687635c5fdd544916))
* **grant:** issuing a role says of it what a typed grant is told ([c1912c1](https://github.com/this-is-tobi/rta/commit/c1912c157169542e61f6df7f53a1b8bab2029583))
* **grant:** what grant issue has to say of its lines is a warning ([0d09ff9](https://github.com/this-is-tobi/rta/commit/0d09ff9339979455509377a286c355aeb2b12252))
* **grant:** what is issued names the window its grants have ([cb7a4ea](https://github.com/this-is-tobi/rta/commit/cb7a4ea625a8f0e50e3d40f8422085396e486a6e))
* **mcp:** a call is not told to use a result that may not exist ([0dd38ed](https://github.com/this-is-tobi/rta/commit/0dd38edd333d1844a670e54cfeed20811389b2aa))
* **plugin:** a dial refused through a forward is asked of the forward, not of a setting ([fd6e377](https://github.com/this-is-tobi/rta/commit/fd6e3774456840d4bf27486048f9b97aa02b13e7))
* **plugin:** a redirect within the address is not said to lead to another one ([d5fd3c2](https://github.com/this-is-tobi/rta/commit/d5fd3c242111744c37632c7602d0b7354e50d533))
* **tui:** the password of an address typed into a box is not shown ([564b2d2](https://github.com/this-is-tobi/rta/commit/564b2d2dc16ac81c2a60e245515e18bbe5b9eb8f))


### Performance Improvements

* **audit:** a recursive scan asks a directory only for what it lists ([191b90f](https://github.com/this-is-tobi/rta/commit/191b90f929d8fbbeac212d2514efb806bcd41da8))


### Code Refactoring

* **plugin:** a Service says why its product redirects in one field ([1f4e60d](https://github.com/this-is-tobi/rta/commit/1f4e60d7e0743c3c55c415ec392d458d5d62ce61))
* **plugin:** what only the host calls is no longer in pkg/plugin ([50d54d8](https://github.com/this-is-tobi/rta/commit/50d54d8793cb77f1ee18c63779fa52b555febd6c))


### Dependencies

* **deps:** update go modules ([8aae1b9](https://github.com/this-is-tobi/rta/commit/8aae1b9589fb53cbebb34eb7972f0fd432699ed6))

## [0.88.0](https://github.com/this-is-tobi/rta/compare/v0.87.2...v0.88.0) (2026-12-27)


### Features

* **agent:** the usage page names the sessions that cost the most ([bbeaffb](https://github.com/this-is-tobi/rta/commit/bbeaffbea6aee27437ae89663b274c8eeff78c1c))
* **agent:** the usage page says what the cost went on ([d00be53](https://github.com/this-is-tobi/rta/commit/d00be536d9efee90e4ed3d4de1c1d2d0de446662))
* **agent:** the usage page says which projects the cost went to ([00cdb9a](https://github.com/this-is-tobi/rta/commit/00cdb9a80445537ecd285dbb6e5d0ade45c10e88))
* **grant:** a grant issued on a server names the waiting calls it lets on ([a3689f3](https://github.com/this-is-tobi/rta/commit/a3689f3b62d232e534949ca63586d6a58d307202))
* **usage:** the token totals say who made a call and how large its prompt was ([199482f](https://github.com/this-is-tobi/rta/commit/199482fc317b4059b12108d259fc768622fc1c2d))


### Bug Fixes

* **agent:** an approval that fails says which grant was not issued either ([87f9f80](https://github.com/this-is-tobi/rta/commit/87f9f804b800e7d5fd8d62a6ef2b1849c138504b))
* **agent:** spend since a day no longer counts the hour before it ([26121da](https://github.com/this-is-tobi/rta/commit/26121da04114166d09a8d4ffc54e63a97367f2a4))
* **agent:** the usage page names a project as the session list does ([cb1163b](https://github.com/this-is-tobi/rta/commit/cb1163bcc0e3f948c7ccfa5f3d9d94738904bdc7))
* **cli:** a signal while the plugins load runs no command ([18170fa](https://github.com/this-is-tobi/rta/commit/18170fa1114d912deaf3703565f6cc700104fc20))
* **codec:** large conversions take turns ([c2663ef](https://github.com/this-is-tobi/rta/commit/c2663efcf72679f1cc01a2f8f199924f661c0bb3))
* **grant:** a grant names the servers that refuse it for their guard ([1a4ee45](https://github.com/this-is-tobi/rta/commit/1a4ee450e28095c4539aee5ac217f696307ffe09))
* **grant:** a server drafts no grant that its policy forbids ([2c4f110](https://github.com/this-is-tobi/rta/commit/2c4f110bce69695df76618a0ced5b15731cc96ca))
* **grant:** the TUI shows what a server noted of the grant it issued ([8a022e5](https://github.com/this-is-tobi/rta/commit/8a022e5baea943ab99bddad746d2a64d311ef9c8))
* **mcp:** one row too large for its page no longer refuses the page ([e07e9a7](https://github.com/this-is-tobi/rta/commit/e07e9a787e0a1fe9905a39c788f0ee2652b8af37))
* **operator:** a change that got no answer is not said to have failed ([6eda882](https://github.com/this-is-tobi/rta/commit/6eda882be3014acd7f86bd1a2b70e37cf69dc226))
* **plugin:** a cancelled command ends a plugin that is still starting ([7a5a27f](https://github.com/this-is-tobi/rta/commit/7a5a27f4daf4d93ee0d3bb132ee0276a09d1ba02))
* **tui:** a text box keeps the tabs of its text ([3eb88e2](https://github.com/this-is-tobi/rta/commit/3eb88e2efb41df5e00f22bc60d3498df99104659))
* **tui:** ctrl+e opens the text of the box it is pressed in ([861158b](https://github.com/this-is-tobi/rta/commit/861158bdba3f81049f936aea1ff7f6049e066f79))


### Performance Improvements

* **plugin:** a command loads only the plugins it can need ([8e48c4c](https://github.com/this-is-tobi/rta/commit/8e48c4cdefa1ff60d4040b75408ae0297c9b28bd))

## [0.87.2](https://github.com/this-is-tobi/rta/compare/v0.87.1...v0.87.2) (2026-12-27)


### Bug Fixes

* **grant:** a config that states what the agent gave is not said to have moved ([834f5b9](https://github.com/this-is-tobi/rta/commit/834f5b995206c39dac7a06401f17faba2711b128))
* **grant:** a grant an open server still honours is not said to cover nothing ([ad7de38](https://github.com/this-is-tobi/rta/commit/ad7de385be0cff927f4fe4897468811bcf07e787))
* **grant:** a grant typed on a screen says what its receipt notes ([5df14bc](https://github.com/this-is-tobi/rta/commit/5df14bcb672d3c9646956d15cde695787a724438))
* **grant:** a plugin replaced under the question is not granted ([895de18](https://github.com/this-is-tobi/rta/commit/895de18863d3f114a726ea84c5ea154fc5f66a49))
* **grant:** the note of an environment is named once ([611ff11](https://github.com/this-is-tobi/rta/commit/611ff11cefe5df8d3eca5fe64c576bbb4a0881e6))
* **grant:** what is listed before the passphrase is on rows of its own ([5a0e4f9](https://github.com/this-is-tobi/rta/commit/5a0e4f9a3bc4e902176b7c9c8415f9be650d231f))
* **plugin:** a plugin's page names the keys a profile does not take ([b84a63f](https://github.com/this-is-tobi/rta/commit/b84a63fde0db172497a3f984dd78243abbb40971))
* **render:** a title longer than the window begins no row of the terminal ([299c231](https://github.com/this-is-tobi/rta/commit/299c231dfb24eed927e5718fc1da80809027fe63))
* **render:** a value of an answer begins no row of the terminal ([a70fa41](https://github.com/this-is-tobi/rta/commit/a70fa41ff25e3dab97a6b279e112e554047f0fc1))
* **tui:** a form box shows the part of a long value its cursor is in ([4c3e64e](https://github.com/this-is-tobi/rta/commit/4c3e64e87ab9e558401ae41b1343e362cf88a385))
* **tui:** blanks cut off a line are not marked as words ([d91a872](https://github.com/this-is-tobi/rta/commit/d91a8725bf3ae7dc03280d685a1e7acd502c442c))
* **tui:** text is measured as the terminal draws it ([661ccc6](https://github.com/this-is-tobi/rta/commit/661ccc64c32fe45ed7b701597ec73e7d06b9a2e0))

## [0.87.1](https://github.com/this-is-tobi/rta/compare/v0.87.0...v0.87.1) (2026-12-27)


### Bug Fixes

* **hook:** a choice before an escaped quote in some code is read once ([2109e1a](https://github.com/this-is-tobi/rta/commit/2109e1aa0058b641aa8b40c4ceac0dd4ae20bb1c))
* **hook:** a command that the code of an interpreter starts is read ([65990ae](https://github.com/this-is-tobi/rta/commit/65990aec3ccb687aa7a99aab7bf37fb4be76b5e8))
* **hook:** a credential in the value of another variable is masked ([53c4b98](https://github.com/this-is-tobi/rta/commit/53c4b98e25ddba08a44dfc120f76d330b9401056))
* **hook:** a file of versions is no credential's ([b53e8fc](https://github.com/this-is-tobi/rta/commit/b53e8fcccc37b6ea5ca965ad501647bf6af2c74b))
* **hook:** a line of open braces or of defaults never closed is read in time ([9ae35c3](https://github.com/this-is-tobi/rta/commit/9ae35c340f9aaa803bd4e44b410fc849658c0ef8))
* **hook:** a made-up password and what a search looks for mark no secret ([d164c0a](https://github.com/this-is-tobi/rta/commit/d164c0adc44717792bcd478a4cc58b38580cb4e3))
* **hook:** a name that only sounds like a credential's marks no secret ([82d7a11](https://github.com/this-is-tobi/rta/commit/82d7a114c2f15cf8225f729cce26651688fd82ec))
* **hook:** a request that the code of an interpreter makes is judged as curl's ([055fa96](https://github.com/this-is-tobi/rta/commit/055fa96b29891c4f0f7780ba7a390d476f9a0274))
* **hook:** a script that the line writes is read where it runs ([98d022f](https://github.com/this-is-tobi/rta/commit/98d022fd8c2054b5c0d92cb31bfac418371100a1))
* **hook:** a variable stands for what the line put in it ([a55fe9d](https://github.com/this-is-tobi/rta/commit/a55fe9dc8feae788e744dde1f8a075f064f3bf53))
* **hook:** how many tokens there are is no credential ([05e6016](https://github.com/this-is-tobi/rta/commit/05e601680dbb455215d71bc704553ec6e8b64341))
* **hook:** the rules that a make reads from its standard input say read in part ([6206659](https://github.com/this-is-tobi/rta/commit/6206659a5eda7a17851fb08c49174a5126c52e21))
* rtk runs the command behind it ([1cbd3a9](https://github.com/this-is-tobi/rta/commit/1cbd3a9e4972c20d75f5746d3fa93761159092b1))

## [0.87.0](https://github.com/this-is-tobi/rta/compare/v0.86.0...v0.87.0) (2026-12-26)


### ⚠ BREAKING CHANGES

* **view:** how something stands is one of six grades, beside the source's own words
* **findings:** the row of a check that could not run says unchecked

### Features

* **doctor:** name the servers that go on with an old plugin or another guard ([f5ffc25](https://github.com/this-is-tobi/rta/commit/f5ffc252fdd196edec41c31f7bc8cd1efb556e90))
* **grant:** warn when a server has another build of the plugin a grant is for ([2d0883c](https://github.com/this-is-tobi/rta/commit/2d0883c28904a78c3c2b0c3ba1d878057e13cfaa))
* **mcp:** rta mcp ring rings the desktop once, to see that a waiting call would show ([ffd2e33](https://github.com/this-is-tobi/rta/commit/ffd2e33aa2e61fc6a0c830b0d61e78374d93ff81))
* **sdktest:** a status in a word nobody graded fails the suite ([a692981](https://github.com/this-is-tobi/rta/commit/a692981793c58504b91e19fcfbe15083a478a23b))
* **view:** how something stands is one of six grades, beside the source's own words ([a6a840c](https://github.com/this-is-tobi/rta/commit/a6a840ccdc89b57a3a741d62297876e9047cecb7))


### Bug Fixes

* **config:** a section for a plugin that is not here says how to get it ([5f9bddd](https://github.com/this-is-tobi/rta/commit/5f9bddd92f46edea56a86ab0646ce8e98f9d89c3))
* **config:** a section whose tiles are of a plugin that is not here has tiles ([8875c6b](https://github.com/this-is-tobi/rta/commit/8875c6bab1b496a34e3a503a7b5447eae619be22))
* **config:** setting a key of a plugin that is not here says how to get it ([76c6658](https://github.com/this-is-tobi/rta/commit/76c6658d7af196fdc259061eea9ed11fb71ec72a))
* **config:** the check names a tile that would draw an error ([f34324f](https://github.com/this-is-tobi/rta/commit/f34324fde6e650e73bb0a6f0f54feb4111868fea))
* **config:** the check names what grant issue would refuse in a role ([11a09f0](https://github.com/this-is-tobi/rta/commit/11a09f0208e6c889efcbc1fad5fa8492825b21ff))
* **config:** the check notes a plugin that a tile or a role names and is not here ([c268dc3](https://github.com/this-is-tobi/rta/commit/c268dc339eba40f29b0eace2da01cdb2248ea2b6))
* **config:** the check passes a set: line that some calls take from the profile ([0a205e8](https://github.com/this-is-tobi/rta/commit/0a205e85644ab155e113471d66620a141c63685a))
* **config:** the check puts a problem of a profile at its key and line ([8724985](https://github.com/this-is-tobi/rta/commit/8724985f429d9579d0394f439cf6f00e27341aad))
* **consent:** one agent cannot take every place of the queue of waiting calls ([650e948](https://github.com/this-is-tobi/rta/commit/650e948a90dfe05d5cc6d3e97aa28fc64db5eaac))
* **dashboard:** add names an unknown input as the tile and the check do ([e53f7cd](https://github.com/this-is-tobi/rta/commit/e53f7cd7529f247263b4b98f2914423dd36d6f04))
* **findings:** the row of a check that could not run says unchecked ([cfb143d](https://github.com/this-is-tobi/rta/commit/cfb143de981e2de7dd867803798f0b1952907aad))
* **grant:** a grant issued from a refusal warns when the section beside its profile changed ([dbe6951](https://github.com/this-is-tobi/rta/commit/dbe695189f4b705a25ef176e226d67438202d2a9))
* **grant:** a refusal that leaves grants standing says which waiting calls they let on ([a9ba86e](https://github.com/this-is-tobi/rta/commit/a9ba86e24bc9da75abd6213647efab80b40349d4))
* **grant:** the receipt misses no call whose use was just spent ([23cf279](https://github.com/this-is-tobi/rta/commit/23cf27968c2ed881a439ce43f379985866b4d43d))
* **mcp:** one late notifier no longer silences the bell, and a click on it leads back ([b128aec](https://github.com/this-is-tobi/rta/commit/b128aec95fc67cd5ad070ec31c5758bffe351d27))
* states that asked for a look were drawn as if nothing were wrong ([2612d67](https://github.com/this-is-tobi/rta/commit/2612d67836bfdfece49aaeb2b474bd0e2bcc5a2b))
* **tui:** a plugin that is not here is worded as the command line words it ([0230456](https://github.com/this-is-tobi/rta/commit/023045658842f7e0648ac1338f3e06c2532e0c82))
* **tui:** the profiles pane says what mends an entry that cannot be used ([171a343](https://github.com/this-is-tobi/rta/commit/171a343ee44f1cf2f725c1963ae52b7d9cca8356))


### Performance Improvements

* **audit:** one run of audit clients reads each link on the way to a file once ([38cd1fc](https://github.com/this-is-tobi/rta/commit/38cd1fc04382232f3bd1f3ad20e2082b12f47ed2))

## [0.86.0](https://github.com/this-is-tobi/rta/compare/v0.85.0...v0.86.0) (2026-12-26)


### Features

* **agent:** a call that names nothing says what it was called with ([6a05480](https://github.com/this-is-tobi/rta/commit/6a054809755227c9caf6962b5ffa259ad6fb0be5))
* **mcp:** a grant lets the call that waits for it go on ([2c496da](https://github.com/this-is-tobi/rta/commit/2c496da36f51f64284469c54e6bbe2b820a4656f))
* **sdk:** a plugin can ask whether its kubectl would go past the proxy ([986988d](https://github.com/this-is-tobi/rta/commit/986988d6b43b8395ed0c851f14ba36d1d681e4ed))


### Bug Fixes

* **agent:** the page points at the refusals it lists ([6e149a9](https://github.com/this-is-tobi/rta/commit/6e149a9f20c7034697059c0488030fb5716484b1))
* **audit:** a rule for any command is seen behind quotes and with the wildcard joined to it ([718155d](https://github.com/this-is-tobi/rta/commit/718155df47311bcdf972e2bded5a7189cbc7c9aa))
* **audit:** a rule for any program the hook sees run another is a rule for any command ([615d75c](https://github.com/this-is-tobi/rta/commit/615d75c67b3817997ffff8dff9acbe40e17aff3b))
* **consent:** a call with a large whole number, or a 1.0 in a list, can be answered ([b437436](https://github.com/this-is-tobi/rta/commit/b437436fef81e1f2cd99bd189e51846266139689))
* **hook:** behind a flag that is not known, both readings of the next word are followed ([c1d5896](https://github.com/this-is-tobi/rta/commit/c1d589675d548c64ab85f54d7d2e186e257276a7))
* **hook:** code in the word of its flag is read, and a command too deep to follow says so ([6a37dc3](https://github.com/this-is-tobi/rta/commit/6a37dc33946a3b3bfe81a5e455c417ba4a031def))
* **hook:** the program, the code and the shell on a pipe are found in more of what a runner takes ([7ec02bc](https://github.com/this-is-tobi/rta/commit/7ec02bc2b1184546f06f80c9243c1121bbe99105))
* **hook:** what a program runs is read for every program the audit knows to run another ([01adb25](https://github.com/this-is-tobi/rta/commit/01adb2542b8238b02be6c8f5162b837f0c59c113))
* **pathguard:** a file of rta's own that is not there yet is refused in every spelling ([58177c6](https://github.com/this-is-tobi/rta/commit/58177c65035a8ad11ddefb804ca7bf9fbec59155))
* **paths:** a leading ~ in RTA_CONFIG and RTA_DATA_DIR is the home directory ([04b4cd5](https://github.com/this-is-tobi/rta/commit/04b4cd51d9ef7a4c5ec609143082e4f1749a3c44))
* **paths:** a path that goes back up after a link is denied where it is opened ([5b2cf84](https://github.com/this-is-tobi/rta/commit/5b2cf844e8b873f1dd33dd975033de20673e5b94))
* **paths:** what rta reads through a link is denied where the link leads ([714a0d6](https://github.com/this-is-tobi/rta/commit/714a0d650d0acd15c4a81965bc0d4ceb17d04835))
* **plugin:** a path written by the data volume keeps its rules ([3ce7626](https://github.com/this-is-tobi/rta/commit/3ce7626c4e6fd76807770a285143539dba443d1a))
* **plugin:** a process is held to what is there when it starts ([4d5be74](https://github.com/this-is-tobi/rta/commit/4d5be74e87224ae81355e2423aa8f3b43e3ee02b))
* **plugin:** an account behind a link in a client's folder is kept as the others are ([abcf6c4](https://github.com/this-is-tobi/rta/commit/abcf6c440cb36b8b2cea94e6b7b2102fd38a8954))
* **plugin:** no plugin clones the folder that a credential is in ([d577baa](https://github.com/this-is-tobi/rta/commit/d577baa0ca5ca2de6a5fe938d15bca2185199d39))
* **plugin:** no plugin writes what an AI client signs in with ([e564096](https://github.com/this-is-tobi/rta/commit/e56409643851200cf354522681bdf933c1aa9541))
* **plugin:** nothing of a plugin's own on the way to what is protected ([a206c78](https://github.com/this-is-tobi/rta/commit/a206c782a6277d2cfe90f37c570f7158a990a9d5))
* **tui:** approve for a while keeps allowing the call ([1a1b433](https://github.com/this-is-tobi/rta/commit/1a1b433be0596111cc876ee6d30df343e944bd7b))
* **tui:** the page of the queue follows the line above it ([dbe2f53](https://github.com/this-is-tobi/rta/commit/dbe2f538c45da0e2196630d997ec28820ec094aa))
* x86_64, i386 and uname26 run another program, as linux32 does ([1edba87](https://github.com/this-is-tobi/rta/commit/1edba87047cd793c5a203873a1b72db4df3c8c53))


### Performance Improvements

* **cli:** a table is drawn with the theme by its address ([704308d](https://github.com/this-is-tobi/rta/commit/704308d7820ec6671cc08ffd2ea773666e890b10))
* **findings:** what adds a finding is compiled once, and not at every check ([e0b5e7f](https://github.com/this-is-tobi/rta/commit/e0b5e7f22edc5634df20a65a5fcce7eb5ae484ac))
* **keys:** a seed is written as words without the word lists of go-bip39 ([c154745](https://github.com/this-is-tobi/rta/commit/c15474568a0eae1f70bb6fa4a7873762aa95605b))
* rows are sorted by one sort, whatever is in them ([8056e56](https://github.com/this-is-tobi/rta/commit/8056e56dede9fdc872b3d505b4c5e221ceed2c3b))
* six short functions are compiled once, and not at every call ([02b89e4](https://github.com/this-is-tobi/rta/commit/02b89e48e05734afa8d6293eec740cb4ce459666))
* **tui:** a Model holds its viewport, spinner and config behind pointers ([e2bcc3a](https://github.com/this-is-tobi/rta/commit/e2bcc3acc3195624b4ac609fb0de2f140705beac))
* **tui:** what makes a hint is compiled once, and not where it is listed ([704645f](https://github.com/this-is-tobi/rta/commit/704645f3d78adaf3c5cf56565469d7d26ac439fa))
* **view:** what makes an error is compiled once, and not at every call ([5fa97e5](https://github.com/this-is-tobi/rta/commit/5fa97e52caf53776a9b5761f2ff02bc9d4fdb081))

## [0.85.0](https://github.com/this-is-tobi/rta/compare/v0.84.0...v0.85.0) (2026-12-25)


### ⚠ BREAKING CHANGES

* **grant:** `rta grant allow` without a target is refused with `core.input.missing`, where it was `core.usage`. The exit code is 2 as before.
* **agent:** the refusal of `rta agent approve --ttl` for a record that ends in a slash has the code `grant.answer.folder`, where it was `agent.approve.folder`.

### Features

* **cli:** the dashboard's list says how tall a tile is, and the receipt the size it was given ([c3b3de0](https://github.com/this-is-tobi/rta/commit/c3b3de05d940746007073c3b50332749e0280ffe))
* **grant:** --from issues the grant a refused call lacked ([dbc4ae8](https://github.com/this-is-tobi/rta/commit/dbc4ae830024531900fec5b34f9d4b2b303d6ffc))
* **mcp:** the row of a refused call holds a stamp of the connection it would have used ([7107347](https://github.com/this-is-tobi/rta/commit/7107347af968e305d6f7fb791b2c7c99e0cd89de))
* **tui:** / searches a page of fields, and one of sections, as it does a text ([fa12620](https://github.com/this-is-tobi/rta/commit/fa1262061f520fc2b77cf4594ba473e1eaaf4e22))
* **tui:** a on a refused call opens the grant it lacked ([762bf8d](https://github.com/this-is-tobi/rta/commit/762bf8d89ce359f561dd344213b9e6944f566b28))
* **tui:** a search looks in the folded sections of a page, and opens one to show a match ([016e358](https://github.com/this-is-tobi/rta/commit/016e358ac7a82e4848c96115221d9190264b1f03))
* **tui:** tab makes the filter of a list a search of the whole page ([45717da](https://github.com/this-is-tobi/rta/commit/45717da9493368b30203a30a47340c0fc8eba7ed))


### Bug Fixes

* a password with a / in it is kept in neither the agent record nor the history ([98ae6fe](https://github.com/this-is-tobi/rta/commit/98ae6fe3311e06b2a5ed7ff98820628c7a958e88))
* a proxy that does not parse is refused, not passed over ([e5b88ac](https://github.com/this-is-tobi/rta/commit/e5b88acab508369e3b2774a7b3a0e336fd57830a))
* **agent:** a grant that answers a call is for the names the call gave ([58a19ff](https://github.com/this-is-tobi/rta/commit/58a19ffa5bf082b2945f50b7e75650d5a8307502))
* an address typed with a password is said back without it ([14d4347](https://github.com/this-is-tobi/rta/commit/14d434764c6b32c60ccd775791f2d1e24c8b01f4))
* **audit:** a comment between two words does not make them one ([bf20518](https://github.com/this-is-tobi/rta/commit/bf20518ad0f8119288229720aaf9f3ed71d4d90d))
* **audit:** a file that has OpenCode read no rule at all has a row ([53a36a0](https://github.com/this-is-tobi/rta/commit/53a36a0e33b1c0b949d3d001ef80edc7592d03dc))
* **audit:** a flag that lets OpenCode's agent change directory has a row ([fa08820](https://github.com/this-is-tobi/rta/commit/fa08820d69c351ced99c4ea91d1e9d4b22c4927b))
* **audit:** a link in a project is another name for OpenCode's own files ([e1508fd](https://github.com/this-is-tobi/rta/commit/e1508fdb35e30078a9b16c6ba7d310fb58108a8d))
* **audit:** a rule for `$HOME\` is one for the home ([40fd9f8](https://github.com/this-is-tobi/rta/commit/40fd9f84ab519668221813abf34b9028f32419ac))
* **audit:** a rule for commands is about one program only where it says so ([1bcfdfb](https://github.com/this-is-tobi/rta/commit/1bcfdfb1aecab7361dc72177a6ed3db81e8eb3b7))
* **audit:** a rule for how a line begins lets all of one OpenCode cannot read ([22377ef](https://github.com/this-is-tobi/rta/commit/22377ef5c13461a4ff7918a772cb5805d1227fb6))
* **audit:** grade OpenCode's file with its references filled in ([dbb3041](https://github.com/this-is-tobi/rta/commit/dbb30411d22aa0c2fb119291d61d4b038fae3110))
* **audit:** read the front of an agent the second time OpenCode does ([4c524c2](https://github.com/this-is-tobi/rta/commit/4c524c2f02955d0ba8c80f3deaf3687d30e6d7f4))
* **audit:** the older form of OpenCode's tools is read in its order ([778850a](https://github.com/this-is-tobi/rta/commit/778850a44d5ba61fe8e05b36c2a2b669b57e3800))
* **audit:** what a front takes back is believed where it has one reading ([d6c0095](https://github.com/this-is-tobi/rta/commit/d6c00952c4ce9f050dfe269de756e9b4dcdac1c6))
* **audit:** what is no character in OpenCode's file has a row and hides nothing ([47c1cf8](https://github.com/this-is-tobi/rta/commit/47c1cf808413dfdb7ea55801d6fabf9e549d7a8e))
* **audit:** what OpenCode's rules leave open is worked out, not tried ([1284eac](https://github.com/this-is-tobi/rta/commit/1284eac29b60dfbedf1927db6bb86637b2493d78))
* **cli:** a terminal that reads no UTF-8 is written nothing outside ASCII ([e47ef25](https://github.com/this-is-tobi/rta/commit/e47ef257056257b2a82e90630f51eee8c64dd5d4))
* **cli:** lay a question out on the rows of its terminal, and mark a line that goes on ([b71d927](https://github.com/this-is-tobi/rta/commit/b71d927be70e579d17d3bc13e62a601742f338f6))
* **cli:** what says an agent's call is laid out as the question about it is ([d58a8d2](https://github.com/this-is-tobi/rta/commit/d58a8d299e86176f832587d2c13340298bf28c15))
* **config:** rta config prints no password of a plugins section or of a tile ([5e3c202](https://github.com/this-is-tobi/rta/commit/5e3c202d225904faa5fe84cbd7ef23829824ea92))
* **consent:** an approval runs the call that was read ([ce1462c](https://github.com/this-is-tobi/rta/commit/ce1462cb96e316dd5cc75877b673bcc0ca11303f))
* **credname:** a credential's file is one in whatever case it is spelled ([2b594a8](https://github.com/this-is-tobi/rta/commit/2b594a899e70e416d80fcf0852ed3249da9e399a))
* **grant:** a grant that is given no time is under the team's ceiling too ([3292011](https://github.com/this-is-tobi/rta/commit/3292011f1ad808fe6160286dc8b53cb5b5abb551))
* **grant:** what is issued after the question on a whole plugin is what it asked about ([cad097e](https://github.com/this-is-tobi/rta/commit/cad097ee609673b03c482e698ec3d06601ec2db0))
* **hook:** a command that another program is told to run is read, wherever it is told ([66c69cf](https://github.com/this-is-tobi/rta/commit/66c69cf0b14708a874ea22ffaba02164580dedda))
* **hook:** a connection that a shell opens as a file is a send ([11fa526](https://github.com/this-is-tobi/rta/commit/11fa5265d625f397d321fd7614c13ed1fb3750b5))
* **hook:** a credential is read from where the command has it ([7501a24](https://github.com/this-is-tobi/rta/commit/7501a244c1f961d121ea41ef6bbc6d50c37511e4))
* **hook:** a program from outside is one however the shell gets it ([953a3d8](https://github.com/this-is-tobi/rta/commit/953a3d8a66934580dc99d8c2772e8855cb274fad))
* **hook:** a word with braces is read as the words a shell makes of it ([ebcd677](https://github.com/this-is-tobi/rta/commit/ebcd6776e81d451a7cb48657316b105e7f871320))
* **hook:** rules that cannot be read are said, and not taken for off ([7cf1536](https://github.com/this-is-tobi/rta/commit/7cf15367d4a81ee928108559248d314327bed475))
* **hook:** what prints a credential is known in every way it is told to ([46461e0](https://github.com/this-is-tobi/rta/commit/46461e0722904e2eb4d6df078ca14b69dd0cb0f7))
* **net:** a failed lookup or dial says which server and which failure ([1cbeeba](https://github.com/this-is-tobi/rta/commit/1cbeeba3f0a41d3ee23d2e172976c6c43da64d1d))
* **net:** a host with its port in it is told how to write the two ([6309260](https://github.com/this-is-tobi/rta/commit/6309260471f5ff7b5c678839aabed7eb17cc7a7a))
* **plugin:** no plugin reads what an AI client signs in with ([f915c4c](https://github.com/this-is-tobi/rta/commit/f915c4ccdb6c6e0a5bc72a3c14a35612782949f1))
* **plugin:** strict keeps a kubeconfig in /etc from a plugin that was not given one ([c759617](https://github.com/this-is-tobi/rta/commit/c759617ea56146f347fb2c29725889d2a156724b))
* **profile:** where a connection leads is shown without a credential, however it got there ([e7bddb7](https://github.com/this-is-tobi/rta/commit/e7bddb73ac37eea14b7975d8bcc7b440ffaec93d))
* **render:** a tab is laid out as wide as it is drawn ([930af5e](https://github.com/this-is-tobi/rta/commit/930af5ea343797857db94e10ba011a767565bfff))
* **textclean:** a credential in an address is masked in the forms its clients read ([fb29903](https://github.com/this-is-tobi/rta/commit/fb299032ecd3d81aab8fa109d051baea9cce2d0c))
* **textclean:** a password is masked however a command line is given one ([28c4fe4](https://github.com/this-is-tobi/rta/commit/28c4fe4710f80971f7812f7f38188f401e27524a))
* **textclean:** the format of a date is no password ([4259a0e](https://github.com/this-is-tobi/rta/commit/4259a0e5de8e94f2d43ef6131b930dda150f89f1))
* **textclean:** what only looks like a credential is neither masked nor marked ([d4e02d4](https://github.com/this-is-tobi/rta/commit/d4e02d421809f9aec18a032ac1a7f40458112b55))
* **tui:** a form whose title cuts its record says the whole of it under the title ([31ae742](https://github.com/this-is-tobi/rta/commit/31ae742933178d4fe2b3f6513ab8fa33f259795c))
* **tui:** a key held down answers no question that it put up ([2f545e8](https://github.com/this-is-tobi/rta/commit/2f545e831d46d38b3e42b5a7c4548b2636ff5572))
* **tui:** a key on the dashboard does not write over what another terminal wrote since ([c2773ef](https://github.com/this-is-tobi/rta/commit/c2773efd94344dc2d6552addcd48529a758efb18))
* **tui:** r runs no write a second time once it has succeeded ([898cafb](https://github.com/this-is-tobi/rta/commit/898cafbde205a793119a8066e51f3f50184e38eb))
* **tunnel:** kubectl is not started behind a proxy variable that does not read ([c5608ae](https://github.com/this-is-tobi/rta/commit/c5608ae74709e282ed1affab0e5e5620493881c4))


### Dependencies

* make test keeps no result for the next run ([a344b81](https://github.com/this-is-tobi/rta/commit/a344b815a8484057c4e9e2ba6e5755e534173de7))

## [0.84.0](https://github.com/this-is-tobi/rta/compare/v0.83.0...v0.84.0) (2026-12-25)


### ⚠ BREAKING CHANGES

* **findings:** `TableFor(req.Surface(), summary)` calls `Table(summary)`.

### Features

* **aicli:** each client's entry says what it reads of a project by itself ([c65cce6](https://github.com/this-is-tobi/rta/commit/c65cce6426f60b2283268ee986a6053b38ec7743))
* **aicli:** each client's entry says where it keeps its sign-in ([41c9848](https://github.com/this-is-tobi/rta/commit/41c984895ebe4b23853fdf8c24c388dfd632913d))
* **audit:** -o sarif writes a report for code scanning ([4830ab6](https://github.com/this-is-tobi/rta/commit/4830ab62aa7f78d36be5e8073cb4b93dc5df94dd))
* **audit:** a finding says which file it is about ([1d21e0c](https://github.com/this-is-tobi/rta/commit/1d21e0c06c38b9b7f4bea01f1719cdb8c45e1cb4))
* **audit:** name the links that lead out of a project where a client reads ([a2445a7](https://github.com/this-is-tobi/rta/commit/a2445a7e430e877ef733f3f22212ef7f9006011c))
* **cli:** --fail-on makes what an answer found the exit status ([44bc2df](https://github.com/this-is-tobi/rta/commit/44bc2df4fdedfabb375ae5c3772cbf5ed9dd8786))
* **cli:** help lists a command's own flags apart from the common ones ([117b5b6](https://github.com/this-is-tobi/rta/commit/117b5b657b7e42c38fb4ff615520cc6f0f6287f6))
* **git:** enter on a commit opens its patch, and on a changed file its diff ([6b69fde](https://github.com/this-is-tobi/rta/commit/6b69fde45b7b18022ef3c01550e995457eeaa4a0))
* **note:** a removed note is kept aside for 30 days unless it is purged ([5d880d7](https://github.com/this-is-tobi/rta/commit/5d880d70e51ba859ddf47666ac6802d07993390c))
* **note:** note restore puts a removed note back, and note removed lists them ([97f7316](https://github.com/this-is-tobi/rta/commit/97f73167fd1d0996eeab070ead306811567d7497))
* **plugin:** a key can open the page of a removal with no form before it ([09f7960](https://github.com/this-is-tobi/rta/commit/09f796051d36871dff052f699b9e8bdc933d90fa))
* **search:** the command somebody knows finds the capability that answers it ([2f0baff](https://github.com/this-is-tobi/rta/commit/2f0baff4f1011244c547c72558716fdfe6f447b4))
* **tui:** { and } make the selected tile narrower and wider ([2f63e29](https://github.com/this-is-tobi/rta/commit/2f63e2949c8eb033fc26bc4be25a71dc7b46141b))
* **tui:** / searches an answer that is a text ([155895d](https://github.com/this-is-tobi/rta/commit/155895d3fbe9b9147dc0d73bea854f6797e05954))
* **tui:** a list asks for the rows its pane has room for ([f428259](https://github.com/this-is-tobi/rta/commit/f4282599390e6f87c0f63166337842e788c64e6f))
* **tui:** ctrl+z takes back the last change to the dashboard ([7842f16](https://github.com/this-is-tobi/rta/commit/7842f16f70d4af008286492f169fd06a93cc6160))
* **tui:** the title of a page says what was asked ([5858851](https://github.com/this-is-tobi/rta/commit/585885137ed579881a39c95f4846285859bb138d))
* **view:** a table can say it goes on without saying of how many ([0014667](https://github.com/this-is-tobi/rta/commit/00146671fbbb354a2254a8a68fb72c3f514c8f19))


### Bug Fixes

* a deep tree is fitted to an answer in a few tries, not one per level ([a81e214](https://github.com/this-is-tobi/rta/commit/a81e21460e8dcda776ee667634d20466b7c7b9e3))
* a proxy that is not written as one is neither asked nor named ([c3ebdc9](https://github.com/this-is-tobi/rta/commit/c3ebdc92e9e518844cc9b20fffc2b6985af325d1))
* **audit:** auditing a project calls no host that its files name ([7d7137c](https://github.com/this-is-tobi/rta/commit/7d7137cafe481d5d8aa61cab36cd231107212397))
* **audit:** no finding of the clients audit is about "3 files" ([ab1175a](https://github.com/this-is-tobi/rta/commit/ab1175a112e3016196fe3f56ca1e64b2fede4fe2))
* **audit:** what a host answers is quoted to a bound ([40842d8](https://github.com/this-is-tobi/rta/commit/40842d80653b97754558addaefa371ad119bc8e7))
* **cli:** a config that does not parse is said once, as what it is ([7533c0c](https://github.com/this-is-tobi/rta/commit/7533c0c14c042ed19ec1d2675fc0875528097384))
* **cli:** a markdown table takes room as its text does ([dc45786](https://github.com/this-is-tobi/rta/commit/dc457865122ea413359dd6087e9aaac703efb0ae))
* **cli:** a row called overall no longer passes a list that is cut ([ba487a4](https://github.com/this-is-tobi/rta/commit/ba487a47af2bfc17e7c6d9abaf66cd7ba4919740))
* **cli:** dashboard add says what a misspelled capability was near ([86207ab](https://github.com/this-is-tobi/rta/commit/86207abe11fec3b4eb2905d7932aee51e14765ab))
* **config:** the check names a dashboard entry that is no tile ([50464fd](https://github.com/this-is-tobi/rta/commit/50464fd15dd6d4354b0fa84e5b955d4dd0aa6b24))
* **doctor:** on Linux the confinement row leaves the config fault to its row ([741621b](https://github.com/this-is-tobi/rta/commit/741621b4417de5379fca4d3c858d087ab7eb7014))
* **findings:** a finding's detail is handed over whole, and the drawing cuts it ([93b0921](https://github.com/this-is-tobi/rta/commit/93b0921f3154bf64232968219dae749b6bc072b3))
* **findings:** on a narrow screen the reference gives way to what was found ([735296d](https://github.com/this-is-tobi/rta/commit/735296db9f3e6fd506abdee742f472060c908fdb))
* **format:** a byte dump and a patch's index line fit 80 columns ([43a3945](https://github.com/this-is-tobi/rta/commit/43a39452d342c342412af6c30aae42130fc8e482))
* **fs:** a file cut short says how much of it is missing ([3295d92](https://github.com/this-is-tobi/rta/commit/3295d92e414275341c34935da1c79c9bda4d4e8c))
* **git:** a file named like a remote is the file it is ([6898bfb](https://github.com/this-is-tobi/rta/commit/6898bfb75e4991be9fd0c2ce664659685e23a362))
* **git:** a path that does not exist is refused inside a checkout too ([341a905](https://github.com/this-is-tobi/rta/commit/341a905ad3c9e9306e3a333b784faec5002cefbb))
* **hook:** a read of a client's own sign-in is a read of a credential ([b4785fa](https://github.com/this-is-tobi/rta/commit/b4785fad374e413351200c0f366bcbc1b630991d))
* **http:** a request nobody answered says how long it waited ([17f337f](https://github.com/this-is-tobi/rta/commit/17f337f4e1fa882b1c6dcc80cc9d45e476b50dc7))
* **mcp:** one long value no longer takes the room of all the others ([2bd0e16](https://github.com/this-is-tobi/rta/commit/2bd0e16286a7580223ddecaa6a03d5e7bffb5d72))
* **net:** net.port tells a port that refused from one nobody answered for ([5656a68](https://github.com/this-is-tobi/rta/commit/5656a6898d5003b8fc9b61f728ec14c796526b36))
* **picture:** the work a picture asks for is bounded, and not only its size ([586f1c9](https://github.com/this-is-tobi/rta/commit/586f1c9654d2f90821900976f5925d76cb9e6769))
* **render:** a tile draws a share as a bar, and how it moved only when it did ([bf97091](https://github.com/this-is-tobi/rta/commit/bf97091d42deb071fbc3423ede7b061df2321e81))
* **render:** one very long title no longer squeezes the columns beside it ([364bbe6](https://github.com/this-is-tobi/rta/commit/364bbe66bdb2840d1211353bee019e335727c5b9))
* **render:** what a cut path does not fill goes to the text beside it ([0a5dd19](https://github.com/this-is-tobi/rta/commit/0a5dd19ba376464fa1204ea057d0bfd119168f3b))
* **tui:** a key acts on a row on the last line of the pane ([c9bb9ce](https://github.com/this-is-tobi/rta/commit/c9bb9ced5742cb539c0d8dde007a3cb9fca90e4f))
* **tui:** a short tile shows a row before its heading ([38bfaac](https://github.com/this-is-tobi/rta/commit/38bfaac07fd31ea940f10d70c4e1be814ececb9f))
* **tui:** the dashboard says what its config states in vain ([fd30a94](https://github.com/this-is-tobi/rta/commit/fd30a94dc25b6c8a7db0a9952ba86774700658f4))
* **tunnel:** a Secret is read by the keys a profile maps, and not whole ([5289853](https://github.com/this-is-tobi/rta/commit/528985330dba88decc6d5eec53d49ad7e92d3fda))


### Performance Improvements

* **agentlog:** the lines of the record are verified on every processor ([e123ad4](https://github.com/this-is-tobi/rta/commit/e123ad4f28646a2497826b70c4f630c0f4fb35cd))
* **app:** a line that names a capability builds that plugin's commands alone ([06e93e2](https://github.com/this-is-tobi/rta/commit/06e93e29c3adf4a3a13678ab44b9d7932b09063a))
* **app:** the configuration is read while the plugins load ([680e349](https://github.com/this-is-tobi/rta/commit/680e3498e1ed69ce5bde9fa69e37495d02d16ed6))
* **mcp:** a tree too large to hand over is not walked to its end ([c692759](https://github.com/this-is-tobi/rta/commit/c692759a80f1646e13d8c9fdcb1b5a0ffd8b3e60))
* **pluginhost:** what a plugin is denied is resolved while it is hashed ([0139dfc](https://github.com/this-is-tobi/rta/commit/0139dfcbe2e451bce3aaf89d3b8b3c33ea804499))
* **registry:** the built-ins are held to the rules by a test and not at every start ([4bddb61](https://github.com/this-is-tobi/rta/commit/4bddb61a39dc5ba61262cc67dec00907643ac86f))
* **start:** a command is over before the garbage collector looks at it ([0b2d588](https://github.com/this-is-tobi/rta/commit/0b2d5885c502bf3bde60b82956815957c78ea958))


### Code Refactoring

* **audit:** the walk up to a repository and the .git file are read once ([7dfb31a](https://github.com/this-is-tobi/rta/commit/7dfb31a8e9fb2f4ecd1ac9f0f56472357bb2f4d7))

## [0.83.0](https://github.com/this-is-tobi/rta/compare/v0.82.0...v0.83.0) (2026-12-24)


### Features

* **audit:** a credential in OpenCode's own settings is found, and not only in a server's entry ([e24c7cd](https://github.com/this-is-tobi/rta/commit/e24c7cd04122cc5d5975cd9736281dd698b824cf))
* **audit:** a credential in the settings of Claude Code, Codex and Gemini CLI is found ([a0d5c63](https://github.com/this-is-tobi/rta/commit/a0d5c632e6daa7a9986d296fd703344d67675c44))
* **audit:** a password after curl's -u, mysql's -p and sshpass's is found in a command ([6e673c8](https://github.com/this-is-tobi/rta/commit/6e673c828cedb861bb7db736f14dffda20d74824))
* **audit:** more of the programs that run any command are known ([d95e6c1](https://github.com/this-is-tobi/rta/commit/d95e6c1249e43f6e53d6364b836ea6db8d9b3845))
* **audit:** what a project's files have OpenCode run and send is named ([c14b2fa](https://github.com/this-is-tobi/rta/commit/c14b2fa373aadf2bae99dd276c90b1557d0efe48))
* **audit:** what OpenCode does without asking is graded, from all of its files at once ([459d0f7](https://github.com/this-is-tobi/rta/commit/459d0f741d609d51bcbfe09009aa0b1f0acad669))
* **jsonc:** where the strings and the comments of a document are, and a mistake that is passed over ([4e42a4d](https://github.com/this-is-tobi/rta/commit/4e42a4df712383964e5462b0d088aad90ba229a4))
* **plugin:** a Service can check the https:// proxy of a plain server against the CA it is given ([771ba42](https://github.com/this-is-tobi/rta/commit/771ba42ed21aeae5001028447ede186b2c3dbf73))
* **plugin:** a Service has a client and a refusal for a host that no setting names ([65735e9](https://github.com/this-is-tobi/rta/commit/65735e9372abac9f82cf84855063333aeae8c155))
* **plugin:** a Service says that a server wants a client certificate ([c8a4902](https://github.com/this-is-tobi/rta/commit/c8a49024d68215a33b43544bd6dd0a5a5f5f6ee2))
* **plugin:** a Service says what its url holds ([59b3767](https://github.com/this-is-tobi/rta/commit/59b3767592075deb4259242994791ee7bd6714b9))
* **plugin:** a Service says why its product sends a redirect, wherever one can be behind it ([ab3c596](https://github.com/this-is-tobi/rta/commit/ab3c59601782ac2fdd1a5d010dfdf4d40dc56010))


### Bug Fixes

* **audit:** a credential in a variable's list of headers is found ([78d5a23](https://github.com/this-is-tobi/rta/commit/78d5a2368efc47e7e538fd10477af50d91171e4d))
* **audit:** a line that prints into a line that prints is read in time ([b60fda2](https://github.com/this-is-tobi/rta/commit/b60fda22151f8bf86693ce5825ac1c7cbd60861c))
* **audit:** a scope, a host, a tokenizer, a client's id and a time are no credentials ([e485f9d](https://github.com/this-is-tobi/rta/commit/e485f9da9d8af1488214d5ec8eb30581ad170ab2))
* **audit:** a table of Codex's written over several lines is read ([8dde31f](https://github.com/this-is-tobi/rta/commit/8dde31f38e343b6689ec8a5b45c161b7287070eb))
* **audit:** an audit that could not make a check exits 1 ([6c6b262](https://github.com/this-is-tobi/rta/commit/6c6b26274f8243d26dfbb84727473f12040b2dc8))
* **doctor:** a proxy setting that does not read is said ([924f8c0](https://github.com/this-is-tobi/rta/commit/924f8c08f6426313a2e92db81a7484a009d1286a))
* **hook:** a call that took too long to judge keeps what was found in it ([c14c3d0](https://github.com/this-is-tobi/rta/commit/c14c3d0e5d2b337dfc47ad38c89de1b272b7a93b))
* **hook:** a command that a variable names for git or a shell to run is read ([43e0e48](https://github.com/this-is-tobi/rta/commit/43e0e48017016fb1ad8052dbcfb02aabff5cb6ff))
* **hook:** a script kept by trap or alias, or split by env -S, is read ([e91db1b](https://github.com/this-is-tobi/rta/commit/e91db1b745fad3686e74d34aa2d3a47d27edd6b4))
* **hook:** a script that reaches a shell through a group or a pipe is read ([b8445ea](https://github.com/this-is-tobi/rta/commit/b8445ea23e0468fc839a1c8efc0fd74d0254adfb))
* **hook:** a script the line makes while it runs is said to be read in part ([76b41ef](https://github.com/this-is-tobi/rta/commit/76b41ef463c7d730d78d221ad07757ed5a506c4e))
* **hook:** a search for a credential's file is one with a wildcard in its name ([af4b5ec](https://github.com/this-is-tobi/rta/commit/af4b5eca0c4bc1eb39bed9ce860d362acee88cbc))
* **hook:** a shell is one by any name, and so is what sudo or su starts ([381d9d9](https://github.com/this-is-tobi/rta/commit/381d9d994413c45769a04559f781e0694b89089e))
* **hook:** a shell that a script starts reads what the script is fed ([57f959a](https://github.com/this-is-tobi/rta/commit/57f959a76b7854f220caffc7eb7b655ec03d93a8))
* **hook:** a wildcard that spells a credential's file is a read of one ([c2def68](https://github.com/this-is-tobi/rta/commit/c2def6853c4668664f604ff1622de5dbaf7c7465))
* **hook:** a word that is a pattern, a filter, a message or a branch is not a file ([7ef224c](https://github.com/this-is-tobi/rta/commit/7ef224c4300486dcfc8fe55b4c29b0ab26eb5a3a))
* **hook:** an esac before the end of its clause no longer fails the reading ([32b8444](https://github.com/this-is-tobi/rta/commit/32b844415db393dc9a1f1e1af4d492554b7288cd))
* **hook:** an option of ssh's that names a key or a password is no credential ([e4a158f](https://github.com/this-is-tobi/rta/commit/e4a158f2ed3dda3c14588656dfd961f7c1ecbed5))
* **hook:** the command an xargs runs is read with the words it is given ([64dc741](https://github.com/this-is-tobi/rta/commit/64dc7419dc5b70e9991b3dc80a192bf02ba50484))
* **hook:** the last of a group of short flags takes the word after it ([779fddb](https://github.com/this-is-tobi/rta/commit/779fddb6dc6779a2dffbd6b5b3f0b79d50ad0d94))
* **hook:** the page of a call no longer fails on a line cut inside a substitution ([5cd27b7](https://github.com/this-is-tobi/rta/commit/5cd27b7c2bd45c4932bb58615cb62f47d0d0dc3f))
* **hook:** what a container, a pod or another machine runs is read ([6383436](https://github.com/this-is-tobi/rta/commit/63834364795eda3eff9f6c35ae17ea7524ef62d2))
* **hook:** what find runs on a file it finds is judged as the command it is ([5fdf97e](https://github.com/this-is-tobi/rta/commit/5fdf97efb8ee4ec994c4bc0dc2e8d98e9d6b060f))
* **kv:** a value that is piped in leaves the passphrase to ask ([2a1070f](https://github.com/this-is-tobi/rta/commit/2a1070f6d864425c8747b8fd171cab0237040aeb))
* **plugin:** a redirect to a host that only looks the same is refused ([28239c0](https://github.com/this-is-tobi/rta/commit/28239c037b6f3caef42b13406a2db44b2323a556))
* **plugin:** a running plugin keeps the private copy it was started from ([4aaa24b](https://github.com/this-is-tobi/rta/commit/4aaa24be52b62b61bd6839519371e72bb910ec38))
* **plugin:** an answer that is not HTTP is said without its words ([5afef6d](https://github.com/this-is-tobi/rta/commit/5afef6d5b12eacc95b3899eddf757ed9928df45d))
* **plugin:** an install leaves no second copy of the plugin ([8599dde](https://github.com/this-is-tobi/rta/commit/8599dde4b9170f6b5f9e116fcb4b548a2677a899))
* the address of a webhook, npm's token and a password after --pw are masked ([db124df](https://github.com/this-is-tobi/rta/commit/db124df06db2a286efc00e77936878d421521239))
* **tui:** a config that does not read leaves an environment its colour ([fba9ae9](https://github.com/this-is-tobi/rta/commit/fba9ae923e92c4ea63b6bedf530acd65b1d5c002))
* **tui:** a refused tile is named once in the line over the tiles ([d4a554a](https://github.com/this-is-tobi/rta/commit/d4a554aba9871fde6f9f1de0b2b9df1a2710e3bd))


### Code Refactoring

* **agent:** drop a field of the record's report that nothing reads ([563b8c2](https://github.com/this-is-tobi/rta/commit/563b8c2d8be0ed6f780ed01f9c459544229d1f56))

## [0.82.0](https://github.com/this-is-tobi/rta/compare/v0.81.0...v0.82.0) (2026-12-24)


### Features

* **cert:** a certificate is trusted by its digest, and each has a row of its own ([97f6721](https://github.com/this-is-tobi/rta/commit/97f672150775da76d7bd0e2ee757eeaf339d56c9))
* **cli:** a credential a pipe may carry is asked for at a terminal ([d533fbd](https://github.com/this-is-tobi/rta/commit/d533fbd160f3cb8f147732e0b7f0cc8b5f02d724))
* **cli:** rta reads the pipe itself, for every command that takes one ([be6a96c](https://github.com/this-is-tobi/rta/commit/be6a96cc01efdc899473520819bf55dee264b1e4))
* kv get, codec and http name the language of what they show ([bb5b9c8](https://github.com/this-is-tobi/rta/commit/bb5b9c835557ea03f0472cb88a9737b9dac39472))
* lifting a lock and trusting a certificate ask in one line ([2f7e543](https://github.com/this-is-tobi/rta/commit/2f7e5437e54d005c4d80d2a113474409200d2792))
* one long line of JSON is drawn over lines ([7621c50](https://github.com/this-is-tobi/rta/commit/7621c505ea5d01c2000921d69756e3787147c30a))
* **plugin:** a key on a row that no row can answer is refused where it is declared ([81960b0](https://github.com/this-is-tobi/rta/commit/81960b0f4176e4d2b870852caa85c68a89780c44))
* **plugin:** a key that changes something can ask in one line before it runs ([fe599b4](https://github.com/this-is-tobi/rta/commit/fe599b4756117e9a136293e0096a3b657e67378d))
* **plugin:** a plugin's call can answer and still fail ([90179b6](https://github.com/this-is-tobi/rta/commit/90179b69edaadff936328711c6f4d414bc582840))
* **plugin:** a plugin's input can be read from a pipe ([1611a4d](https://github.com/this-is-tobi/rta/commit/1611a4d9752632a278f779cabe391fadc01baf8d))
* **plugin:** an error can say what a tile shows in its place ([58852ee](https://github.com/this-is-tobi/rta/commit/58852ee2130980322ecaca821bf1c7536993ccc7))
* **sdk:** a list of credentials can be piped ([5ed6ed0](https://github.com/this-is-tobi/rta/commit/5ed6ed004fb7239da388f4b45f7f8e853d2f1ca5))
* **tui:** a page that refreshes itself says so, and keeps its rows when a refresh fails ([1b49cf7](https://github.com/this-is-tobi/rta/commit/1b49cf7cc3f8b068ffb27775b8d8f9d0deb89421))
* **tui:** an answer says how old it is once it has been there for a minute ([c032201](https://github.com/this-is-tobi/rta/commit/c032201e9a6bd0310ea88c9fedb4de4eb9908c09))
* **tui:** an answer says which environment it came from ([0061cc7](https://github.com/this-is-tobi/rta/commit/0061cc733ed49103a0dedd647d57a53ec3e1f7bc))
* **tui:** how long a call took is said only when it was slow ([16b84bf](https://github.com/this-is-tobi/rta/commit/16b84bf47b33afa9da8459bfccd4606d8f5f4d0d))
* **tui:** the footer says what a key did, and to what ([0e062f6](https://github.com/this-is-tobi/rta/commit/0e062f6dc69d8e2264f67ef13b1196828faad7e7))
* **tui:** the line over a result names the safety class only above read ([e22ec9d](https://github.com/this-is-tobi/rta/commit/e22ec9d3ae9d4aaca56b90804d3803f67917e723))
* **view:** a stored value says what language it is written in ([7b982cf](https://github.com/this-is-tobi/rta/commit/7b982cfd96458cc4fcd95003738369934f095e00))


### Bug Fixes

* a trusted certificate vouches for no more than the key that signed it ([24b1377](https://github.com/this-is-tobi/rta/commit/24b13777de6f7d9f2d9b1e33afe167b3948bdf2f))
* **audit:** w asks what pulled a vulnerable package in on the page too ([92be6c3](https://github.com/this-is-tobi/rta/commit/92be6c36d8773eb490939c518a732af2e84ce3f5))
* **cert:** a digest given empty is refused, and each spelling the help names is read ([98888da](https://github.com/this-is-tobi/rta/commit/98888dadd567897baeec685350f7169b73c509c2))
* **cert:** certificates sent beside a server's cannot push its issuer out ([b86f1f5](https://github.com/this-is-tobi/rta/commit/b86f1f587cb5bc54aaac971a3122703a21c6bf90))
* **cli:** a value that lost a character is not written alone ([599a610](https://github.com/this-is-tobi/rta/commit/599a610590dd22835e8c792923e154ee1b7543af))
* **kv:** a store left unlocked is locked again after a night asleep ([bf636f4](https://github.com/this-is-tobi/rta/commit/bf636f47156d066237702c565a5802892c9467e7))
* **plugin:** a key that asks first cannot be bound to enter ([7fd4950](https://github.com/this-is-tobi/rta/commit/7fd49508d7d57678cfca26b2792da6bcc0093d94))
* **sdk:** one value that is not text no longer fails the whole answer ([93be7b5](https://github.com/this-is-tobi/rta/commit/93be7b5263310dc4501a169252ca594922294cba))
* **tui:** a click or a paste takes the question in the footer away ([4072ebf](https://github.com/this-is-tobi/rta/commit/4072ebfd6110240a1292aede42a6c9f3653c9172))
* **tui:** a form opened off a row says in its title which record it is for ([b63f7f9](https://github.com/this-is-tobi/rta/commit/b63f7f9613574cf3e57946358df7b837b575c767))
* **tui:** a key does not act on a name with a character lost in it ([6afceab](https://github.com/this-is-tobi/rta/commit/6afceab912bd24ee7dbed2bc54bca7167facd383))
* **tui:** a key does not act without a place it cannot read ([cdd9cf9](https://github.com/this-is-tobi/rta/commit/cdd9cf9361acc1bb2178babf16dcfcf03c5d302a))
* **tui:** a key held down never answers the line, and a line enter put up takes y ([4f3783f](https://github.com/this-is-tobi/rta/commit/4f3783fe03eccdfaa1d6c48d3a849d1fd15c88ff))
* **tui:** a key of a pinned tile goes where the tile is ([ca63bc1](https://github.com/this-is-tobi/rta/commit/ca63bc16058b860de2a9fe570c4e6e1bf24a7570))
* **tui:** a key of a record's page fills every box its Seed names ([fde3deb](https://github.com/this-is-tobi/rta/commit/fde3deb59d44c8eb3207976c8bc616f9a896cdcb))
* **tui:** a key on a tile about one record no longer asks for a row ([ca4eb81](https://github.com/this-is-tobi/rta/commit/ca4eb813cb12a1777c9f799e906e62fae5dbdfc4))
* **tui:** a key onto another plugin's capability never runs on the press ([85c9d21](https://github.com/this-is-tobi/rta/commit/85c9d21cb6104df8df65b680ad31cc58c2e79085))
* **tui:** a key takes the repository its page found in the checkout ([75b93e3](https://github.com/this-is-tobi/rta/commit/75b93e36661afa74020cef36a6d9564f6f12dbf4))
* **tui:** a key that runs at once takes along what its page was read with ([754c59c](https://github.com/this-is-tobi/rta/commit/754c59c9a959b57a8e717ab3e146c708bf2ce32a))
* **tui:** a key with no form stops on a name the row shows escaped ([c77ac81](https://github.com/this-is-tobi/rta/commit/c77ac8129d61e9bd7f360b46ff35d67e349e4ca3))
* **tui:** a line or a cell a page masks is never read into a box ([3509919](https://github.com/this-is-tobi/rta/commit/3509919ac4f3285f39f2567c2c9bd6e29053c24c))
* **tui:** a name a page draws quoted is not read into a box as its drawing ([624dbcf](https://github.com/this-is-tobi/rta/commit/624dbcf6d76aa7ec982e0de555e81fe9f583c60b))
* **tui:** a read is not made without the cell its row shows escaped ([41b22aa](https://github.com/this-is-tobi/rta/commit/41b22aaba074fb2c64a674d9b6c414cba24933b9))
* **tui:** a tile that failed is asked again before its pace ([6ce5ec7](https://github.com/this-is-tobi/rta/commit/6ce5ec73877a3c4bf528c4a25a72a3d82942bcbf))
* **tui:** a tile with nothing to show offers no key of its rows ([8b5345e](https://github.com/this-is-tobi/rta/commit/8b5345eeb94ed903f81039a1c2a3534b7160af61))
* **tui:** enter on a confirmation runs only where the confirmation said it would ([9ea540e](https://github.com/this-is-tobi/rta/commit/9ea540e5cf1f5c9d19ded3b4988c37403780108a))
* **tui:** the form of a key onto another plugin's capability drops its label ([96e4560](https://github.com/this-is-tobi/rta/commit/96e45605603d6438af7cb7029e86fd536d537a90))
* **tui:** the line a key asks shows a URL without its password ([ec9f4c1](https://github.com/this-is-tobi/rta/commit/ec9f4c1b6fecd2b42ad2fe29f37890fb1e25f7c8))
* **tui:** the line a key asks shows every input it has rows for, and counts the rest ([630448a](https://github.com/this-is-tobi/rta/commit/630448a906f26030931279c21c296f5d6fb5000d))
* **tui:** the record a key asks about is shown as a record, shortened in its middle ([fb8fc4d](https://github.com/this-is-tobi/rta/commit/fb8fc4d2ef2dd4d2bec09c292a164f65520d8b32))
* **tui:** the time the machine slept counts for a tile ([75ec051](https://github.com/this-is-tobi/rta/commit/75ec0519866f44d805ad769f5bc488f08aca85a1))


### Performance Improvements

* **kv:** only a large derivation hands its memory back ([669e805](https://github.com/this-is-tobi/rta/commit/669e805133ec7595ccb7d8bc4129159c1f488211))
* **tui:** the catalogue's list is held behind a pointer, and the binary is smaller for it ([6d4454c](https://github.com/this-is-tobi/rta/commit/6d4454c92835ea914e491c9806157aee12c74ae4))


### Code Refactoring

* **http:** laying a JSON document out is a package of its own ([f0c7703](https://github.com/this-is-tobi/rta/commit/f0c77038b39c40a5a8f6578fac9cc06078782a00))

## [0.81.0](https://github.com/this-is-tobi/rta/compare/v0.80.0...v0.81.0) (2026-12-23)


### Features

* a picture that is a page is read by its width ([2eb9801](https://github.com/this-is-tobi/rta/commit/2eb9801de0cb5f9f2a8b0e6dc385b20a4ccd342e))
* **audit:** a server turned off in a word its client does not read is said to be on ([05c6364](https://github.com/this-is-tobi/rta/commit/05c6364e507a9718818790754f53cc63ea38acd2))
* **audit:** moving a secret out of OpenCode's file says where it is read then ([83989b2](https://github.com/this-is-tobi/rta/commit/83989b2b96ebbc6c52447cfbd89533a50b92b07a))
* **fs:** a picture is shown as one ([b7776cc](https://github.com/this-is-tobi/rta/commit/b7776cccf6f5ae029c73efd6a381dd7b1bb194f8))
* **fs:** enter on a line of a listing shows what it names ([4a6c4b7](https://github.com/this-is-tobi/rta/commit/4a6c4b743a3148161ab69459c7ba120ba36e6208))
* **fs:** show a file as what it is ([5fa5e86](https://github.com/this-is-tobi/rta/commit/5fa5e8607a5f57f29724c5ef32b93838dafea39a))
* **kv:** enter on a key of the store's tree opens its page ([b935afa](https://github.com/this-is-tobi/rta/commit/b935afa43a7839e8cfbaee9d39b1f68ca78b6062))
* **mcp:** register rta and other servers with OpenCode, through its own command ([7a10dba](https://github.com/this-is-tobi/rta/commit/7a10dba5fa5022454e5116b15020bddd8b937825))
* **plugin:** a tree says what its nodes are, and a key opens one ([7df8b97](https://github.com/this-is-tobi/rta/commit/7df8b9714533007b1bfd1fff551ffed582ffad56))
* **render:** a log is drawn by how bad its lines are ([b1a7d44](https://github.com/this-is-tobi/rta/commit/b1a7d44a803c92f1c6b0fa5d0f19b168802ee74e))
* **render:** a terminal draws a picture, and a pipe is handed the file ([8092c2f](https://github.com/this-is-tobi/rta/commit/8092c2fd2c73a673a45cba5153d84b5d1343c65c))
* **sdk:** an answer can be a picture ([d919f3f](https://github.com/this-is-tobi/rta/commit/d919f3f4deb336956571ae489e5f35ab54240b5b))
* **tui:** [ and ] turn the pages of an answer ([34a2fce](https://github.com/this-is-tobi/rta/commit/34a2fcebf5e9bfefbda328cfec005617e4f29606))
* **tui:** / filters a tree to the nodes it finds and the branches they are under ([c2e9141](https://github.com/this-is-tobi/rta/commit/c2e914101b401c2d4195c9af24b6c5de9cf21d68))
* **tui:** a key opens the node under the cursor, beneath the folder listed ([595b980](https://github.com/this-is-tobi/rta/commit/595b980dbb9a43e90f499521876a212ad900abca))
* **tui:** a picture is drawn in the pane, in pixels where the terminal can ([782132a](https://github.com/this-is-tobi/rta/commit/782132a6e7f58b9f5a85babb0fe3ff6114cad9f5))
* **tui:** a tree is walked a node at a time, as a table is a row ([aa0b1c8](https://github.com/this-is-tobi/rta/commit/aa0b1c821a66050aaa03af5e1cfc7c9642662f7a))


### Bug Fixes

* **audit:** a client's file with comments in it is graded as one without ([69797fb](https://github.com/this-is-tobi/rta/commit/69797fb54511981bbcd6fc71e04237231a670c22))
* **doctor:** a registration that is off, or beside a file nobody can read, is said to be ([67077a6](https://github.com/this-is-tobi/rta/commit/67077a61398da867b9df654ba901811fb1fd74cd))
* **jsonc:** a trailing comma with a comment after it is dropped too ([7aa6b58](https://github.com/this-is-tobi/rta/commit/7aa6b58ef017998ce4189c20e5cf60d0511b9af7))
* **render:** markdown that is the whole answer goes into a pipe as it was written ([5e0c7f8](https://github.com/this-is-tobi/rta/commit/5e0c7f872a6b3a7a8b3bee9571bd7f334530dc9a))


### Code Refactoring

* **aicli:** a client's entry says how its file writes a server, and where its files are ([d747502](https://github.com/this-is-tobi/rta/commit/d747502172001310bf71f84e0b82d89cf4abc37d))

## [0.80.0](https://github.com/this-is-tobi/rta/compare/v0.79.0...v0.80.0) (2026-12-23)


### ⚠ BREAKING CHANGES

* **git:** git.overview no longer fails as git.status.timeout. It answers, its `status` says `warn — working tree could not be read`, and so does its `working tree` row.

### Features

* **agent:** a line of a tile opens with how long ago, not with what happened ([085d81d](https://github.com/this-is-tobi/rta/commit/085d81d420920e4437652ea97cb9ec0db40d63af))
* **agent:** a tile says when a plan near its limit comes back ([9f19c41](https://github.com/this-is-tobi/rta/commit/9f19c41be9d548499b9e4fff78921000a10280e4))
* **agent:** the overview says how long is left to answer a call that waits ([4be8c6a](https://github.com/this-is-tobi/rta/commit/4be8c6a3b4d13d633ae9ba204d12cc64ad0268df))
* **agent:** the overview says what each live session is doing ([5b67b58](https://github.com/this-is-tobi/rta/commit/5b67b58a858ff8ffec477a8fbc2c5964dd2b8bf5))
* **agent:** the overview's page answers what waits, and fills in the grant a refusal needs ([634bef8](https://github.com/this-is-tobi/rta/commit/634bef89f31c96c8ca34e90ba5564e60361176cd))
* **git:** on the repository tile the last commit opens with its age ([b47c86b](https://github.com/this-is-tobi/rta/commit/b47c86b173bb9b1255362e13351d49704b76b590))
* **git:** the overview carries its counts as numbers ([2865809](https://github.com/this-is-tobi/rta/commit/286580971bfa4db5658c9e166587d303166a49cc))
* **git:** the overview says what is half done to which branch, and how to go on ([29e7705](https://github.com/this-is-tobi/rta/commit/29e7705188d27f8091bffa24629a87ca90e89009))
* **git:** the overview says which repository it is about ([2941661](https://github.com/this-is-tobi/rta/commit/29416617211cc576a971413ed14ec9ff8c61cbd6))
* **git:** the repository tile says whether to push or to pull before the upstream's name ([da5bc09](https://github.com/this-is-tobi/rta/commit/da5bc09d7d41c9d5e923802dfd9402d7ee56ea08))
* **grant:** a tile of the roster says who holds each grant ([326352d](https://github.com/this-is-tobi/rta/commit/326352d2aabc5e1ce9336491069658f4a11d69b5))
* **http:** a response's status is graded by its class ([4f8bac6](https://github.com/this-is-tobi/rta/commit/4f8bac6306d248090a86b36ed413a0c7181cfd37))
* name the language of patches, bodies, files and settings ([ac2acb6](https://github.com/this-is-tobi/rta/commit/ac2acb648ab63e6f36b9bce7a304166a5905aee2))
* **net:** the report lists what this machine listens on, and folds its idle interfaces ([e25c2e6](https://github.com/this-is-tobi/rta/commit/e25c2e6f0c5895c1a8288fd7e50c035b0d1e0fb1))
* **note:** a tile of the notebook says how late a note is, and what it is ([7c55a23](https://github.com/this-is-tobi/rta/commit/7c55a2337e0718933ca4ac598547c788d2dc6ac4))
* **render:** -o md writes a text as a code block under its language ([099241b](https://github.com/this-is-tobi/rta/commit/099241b9a84677b2ea5af64bb99938ab11b97fcc))
* **render:** a column its table can do without takes nothing from a tile's title ([2b6f832](https://github.com/this-is-tobi/rta/commit/2b6f832d8a89fb804acc791914bec49d0a8e6562))
* **render:** a line is drawn in the colour of the word declared for it ([ecf9224](https://github.com/this-is-tobi/rta/commit/ecf9224126aff34a2b7ef2330947d76d82d58c8c))
* **render:** a text is drawn in the colours of its language ([f9e81ea](https://github.com/this-is-tobi/rta/commit/f9e81ea0e4d012129ca301bd875afc6208f44b76))
* **render:** find the parts of a text by the language it is in ([ba0b9eb](https://github.com/this-is-tobi/rta/commit/ba0b9eb40de1032a6350febfdfe38345cfebb5ba))
* **render:** markdown draws its tables, and its code in colour ([cc13fce](https://github.com/this-is-tobi/rta/commit/cc13fce0370edb3a0cd1ce97550006d1d58c24d1))
* **sdk:** a text says what language it is written in ([11fe3c4](https://github.com/this-is-tobi/rta/commit/11fe3c4ea81a778d218dbd3124ce07bc710b2d6b))
* **sys:** a disk line that is not ok names the disk and what is left, and counts inodes ([cfa9821](https://github.com/this-is-tobi/rta/commit/cfa9821199700fc2d34f3e6e0b89e5c5ac24e7a1))
* **sys:** the report opens with the verdict, then with the processes behind it ([119897c](https://github.com/this-is-tobi/rta/commit/119897c77171b501bd08fdf259c7be1fa5cf8a12))
* **tui:** a list's own keys lead the bar, and from a tile open the page that has its rows ([5613265](https://github.com/this-is-tobi/rta/commit/5613265c09be60cc43492e6b24f04cb16f5b98f2))
* **tui:** y copies a text as the text ([bdc0c6b](https://github.com/this-is-tobi/rta/commit/bdc0c6b669f039e35448ebd9e436c02576cb956b))
* **view:** a line of a page can declare the word it is graded by ([bdf580f](https://github.com/this-is-tobi/rta/commit/bdf580f21c659789877b4fd29c8e6f59a30e303c))
* **view:** the verdict an overview opens with is for every plugin ([642c3c4](https://github.com/this-is-tobi/rta/commit/642c3c40235499ec4180807433af87b959110408))


### Bug Fixes

* a name, a title or a setting is not graded by the word it begins with ([748f039](https://github.com/this-is-tobi/rta/commit/748f0399478277df4c785f82f3c0ef1e7141c6c5))
* **agent:** a call past its deadline is not said to be waiting ([982a338](https://github.com/this-is-tobi/rta/commit/982a338bcd2bb842b16922a21f0ab0819a0fe79c))
* **agent:** a folder's name cannot add a line to a page about a session ([8d1e07f](https://github.com/this-is-tobi/rta/commit/8d1e07fe60f8c10c5c29124f64aeacf31d03b70a))
* **agent:** nothing an agent wrote is coloured as a verdict where a person approves it ([0f71af5](https://github.com/this-is-tobi/rta/commit/0f71af51877d79fd66fc6cfa8045d3c0f67a7878))
* **agent:** the overview opens with a record that no longer verifies ([dd2f8e1](https://github.com/this-is-tobi/rta/commit/dd2f8e1f9c5232417db5c4dd90cfe5231cec483c))
* **agent:** the overview says that a waiting request was rewritten ([8dfc959](https://github.com/this-is-tobi/rta/commit/8dfc959978929804dd815fc1c23c49e43bfc3eea))
* **git:** a branch far behind, or of a shallow clone, is not said to be ahead ([c1b5e82](https://github.com/this-is-tobi/rta/commit/c1b5e829c838f92bc121ee8b9bdd7a206e5bd3da))
* **git:** a tree too slow to read is one line of the overview and not all of it ([b47e165](https://github.com/this-is-tobi/rta/commit/b47e1657688396f7910fe4c6e8cc2007f9781e62))
* **net:** the report says which of its lines could not be read, and survives its interfaces ([d094214](https://github.com/this-is-tobi/rta/commit/d0942146da3534adea46343908f96ac6cdd06413))
* **note:** a due date is counted in days of the calendar ([4597537](https://github.com/this-is-tobi/rta/commit/45975375f4e9971b4b437955e7e31dfc94ae3f96))
* **sys:** a memory line in amber says it is the pressure, and swap on a Mac is an amount ([11a7b8d](https://github.com/this-is-tobi/rta/commit/11a7b8df279b3a81e2ddd9a635f5f79888a55d13))
* **tui:** a name spelled like the mark for none is still a name ([4b54f14](https://github.com/this-is-tobi/rta/commit/4b54f14ae20f45217129ceef48c9c1bbeca951d1))


### Code Refactoring

* **git:** the name of a repository is the last part of its path as it is shown ([026b3ec](https://github.com/this-is-tobi/rta/commit/026b3ec46dab43a7a77f75842902eda960ebf883))
* one test says whether an answer is drawn in a tile ([667849a](https://github.com/this-is-tobi/rta/commit/667849a5f83de766ce6b007e9b2df52cfbcbf171))

## [0.79.0](https://github.com/this-is-tobi/rta/compare/v0.78.0...v0.79.0) (2026-12-23)


### Features

* **mcp:** register any server with a client, its secrets handed over from the store ([56e7a6e](https://github.com/this-is-tobi/rta/commit/56e7a6e3cec9852a0e2957788c2d2d984e4a29a5))
* **mcp:** register with Copilot CLI through its own command ([72bbbe8](https://github.com/this-is-tobi/rta/commit/72bbbe8bc1bd786907408f5a92659a20380d7e73))
* **plugin:** a server that answers TLS in the clear is said to do so ([ad99725](https://github.com/this-is-tobi/rta/commit/ad99725ca39cf8944743195bc257b8c739278ded))
* **plugin:** a Service can wait for an answer as long as its caller does ([32dc7da](https://github.com/this-is-tobi/rta/commit/32dc7da45b414573aea27f9bc18acb6d54f19afa))
* **plugin:** a Service says what a next call takes to reach the same server ([1e6f7d2](https://github.com/this-is-tobi/rta/commit/1e6f7d2117d75d225a512d5e8761ffb76a58fcfb))
* **plugin:** an HTTP answer the service never gave is read in one place ([77b7bab](https://github.com/this-is-tobi/rta/commit/77b7baba96fae7af51441ac49fa4276c71c57c66))


### Bug Fixes

* **audit:** a token is found wherever a server's entry holds it ([6e9ac97](https://github.com/this-is-tobi/rta/commit/6e9ac97f37725a8ac9bc6d0aa33a07ffc8bfad61))
* **mcp:** an install drops nothing a client's entry has, and never another server ([119668b](https://github.com/this-is-tobi/rta/commit/119668b3f2947ca7efa03c175892413ea1f22f47))
* **plugin:** a CA read for one call is named by its setting in every refusal ([0450648](https://github.com/this-is-tobi/rta/commit/045064887fb93221076e7ff0324e0021c6265602))
* **plugin:** a certificate that names no host is not answered with a name to give ([3cecd15](https://github.com/this-is-tobi/rta/commit/3cecd155d4984b58c35d39c5b13e56da4fa92372))
* **plugin:** a host that does not exist marks the setting to correct ([7202b7a](https://github.com/this-is-tobi/rta/commit/7202b7a3c21bad695c5a2d661a0321a31ac69a02))
* **plugin:** a next call names its TLS files by their whole path ([2118087](https://github.com/this-is-tobi/rta/commit/2118087edff8a15933f8bbb9ca60d8ab06498c30))
* **plugin:** a port nothing listens on names the setting that holds it ([05d5d5d](https://github.com/this-is-tobi/rta/commit/05d5d5d4b1c0062377c8829071a1918f5eb65e0b))
* **plugin:** a refused certificate is said to have been checked for what it was ([fbdc708](https://github.com/this-is-tobi/rta/commit/fbdc70833d6c884a66c6d8f4194631a64f37c423))
* **plugin:** the page of a plugin whose CA a profile can read is written ([d3af2d0](https://github.com/this-is-tobi/rta/commit/d3af2d0412856b1764d46e48da0a4ecd7fc02a55))
* **plugin:** verify-ca is refused without a CA to check the server against ([c26db1d](https://github.com/this-is-tobi/rta/commit/c26db1dbbe8cbfc4ffdded0122482ac70ff8f791))

## [0.78.0](https://github.com/this-is-tobi/rta/compare/v0.77.0...v0.78.0) (2026-12-23)


### ⚠ BREAKING CHANGES

* **sdk:** sdktest.Check fails a sdktest.Skip or a sdktest.Preview whose reason is empty. Say why the rule does not hold there.
* **sdk:** sdktest.Check fails a plugin that declares a connection by hand. Take the settings from the Fields() of a plugin.Service, or say why not for the whole plugin with sdktest.Skip(sdktest.RuleService, "<plugin>", "<why>").

### Features

* **audit:** offer the store for a credential in a client's file ([e90d941](https://github.com/this-is-tobi/rta/commit/e90d941481f49101326fd599d46c5d835775d570))
* **doctor:** name the entries that open with no passphrase ([5b49dbf](https://github.com/this-is-tobi/rta/commit/5b49dbf9da2f7a59287ff0839e10a670d06285b6))
* **kv:** hand entries of the store to a program ([e8dec97](https://github.com/this-is-tobi/rta/commit/e8dec97eff5ff68b68082f864f868fabbdefbd07))
* **kv:** let programs read chosen entries with no passphrase ([fa6169d](https://github.com/this-is-tobi/rta/commit/fa6169da917ece0283dbfe9211c433f11109e9a9))
* **kv:** say when a value read from a file ends with a line break ([5daceb7](https://github.com/this-is-tobi/rta/commit/5daceb75ca538cdcaf826da11a085e9b3e9efb3a))
* **kv:** say which servers an entry is handed to ([c427344](https://github.com/this-is-tobi/rta/commit/c427344649dd2e7aaccf2ae6781bee8922c096eb))
* **match:** say which characters of a text a query matched ([81da442](https://github.com/this-is-tobi/rta/commit/81da4425a4803da78c4793bb70976168d017eead))
* **plugin:** scaffold a plugin that connects to a service ([6ec8e96](https://github.com/this-is-tobi/rta/commit/6ec8e96e78a18128157a449b00ab7008e9014709))
* **sdk:** hold a plugin's connection to plugin.Service in the conformance suite ([c23cacb](https://github.com/this-is-tobi/rta/commit/c23cacb0a801d863683ad03442dd04cd82b3260c))
* **tui:** give the catalogue's summary the room the other columns leave ([7653e6a](https://github.com/this-is-tobi/rta/commit/7653e6a29dac23d9022731809145b5e02693f5a8))
* **tui:** mark what a query matched in the lists it narrows ([d72ba6c](https://github.com/this-is-tobi/rta/commit/d72ba6cfc2789d0c968c86da38bbac5ab3ab27e2))
* **tui:** say what an agent needs in two short words in the catalogue ([b292485](https://github.com/this-is-tobi/rta/commit/b2924850b85890d6c3cf2d2a4f1f484abcd83ebf))
* **tui:** show what the policy leaves no grant for in the catalogue ([3c28ebb](https://github.com/this-is-tobi/rta/commit/3c28ebb70ae9a16f3e06d9324232f8356a98d0ab))


### Bug Fixes

* **activity:** a line cut short no longer costs the event written after it ([b65bdcd](https://github.com/this-is-tobi/rta/commit/b65bdcd2754990e66db7d78f15902b76af4e42d5))
* **agentlog:** a line cut short is no longer reported as a removed entry ([2b88f44](https://github.com/this-is-tobi/rta/commit/2b88f442e14a455cc67c6a691818724072b9eeb8))
* **agentlog:** the newest calls are the newest past a line that does not read ([09d0cbe](https://github.com/this-is-tobi/rta/commit/09d0cbeb49c43507df90fb3a52e5d757bc34f8c5))
* **audit:** find a client's credentials in arguments and urls too ([cb4e8e6](https://github.com/this-is-tobi/rta/commit/cb4e8e61ee046817270e9b9aa0b4e18eceee9a28))
* **audit:** grade a server that rta starts by what it is ([82c8f99](https://github.com/this-is-tobi/rta/commit/82c8f99991d38fd54ab3c6d994e28a3644f9301d))
* **credname:** a passphrase and a shortened password name a credential ([d14b753](https://github.com/this-is-tobi/rta/commit/d14b753ecedb0e9b4c20866d0a70fc1470a058d0))
* **explain:** name no grant for a capability only a person can call ([a21cb7d](https://github.com/this-is-tobi/rta/commit/a21cb7d86ca678b903ccfd03cb02ac172c9338e0))
* **filelock:** a lock is given up by its silence, not by its date ([b6c4dc0](https://github.com/this-is-tobi/rta/commit/b6c4dc04abfc282c8b7ad7cbfc0f1158ce589a6c))
* **filelock:** of the waiters that find one lock abandoned, one breaks it ([e7e1d34](https://github.com/this-is-tobi/rta/commit/e7e1d34d11d86981a7fd46ef297fc16d5899257b))
* **hook:** a flag before a subcommand no longer hides what it runs ([3767cea](https://github.com/this-is-tobi/rta/commit/3767cea216263ebd5994847009ebe61293ca2316))
* **mcp:** refuse a path argument what rta keeps beside a config file named elsewhere ([da45b6d](https://github.com/this-is-tobi/rta/commit/da45b6d1781c611104073b77ffc95cb2b6d8a504))
* **plugin:** scaffold a plugin whose paths hold a space or a quote ([1b0f251](https://github.com/this-is-tobi/rta/commit/1b0f25151d7447351e3d2d3f256bd12c21ea6db2))
* **sdk:** fail an exemption from the conformance suite that gives no reason ([8252fe4](https://github.com/this-is-tobi/rta/commit/8252fe4e569c29f0c67356d12ab91ea4963ab8d0))
* **sdk:** name the proxy that takes a call and does not carry it ([9270aa8](https://github.com/this-is-tobi/rta/commit/9270aa8a4c1de5d41c3544817eed9777d89166ba))
* **sdk:** word a refusal with no article before the product's name ([291631c](https://github.com/this-is-tobi/rta/commit/291631cbbf821f47e139d0db3d52cc0661d2f359))
* **sys:** a mount that stops answering no longer holds the page or piles up reads ([f44b0be](https://github.com/this-is-tobi/rta/commit/f44b0bef60cfa5542bf5af2379fbe37a5e3b8521))
* **sys:** listing every filesystem no longer mounts the ones mounted on use ([ce2f70a](https://github.com/this-is-tobi/rta/commit/ce2f70a42eaa26bb73fb191ef6909a3266e68415))
* **textclean:** know the tokens of more services by their prefix ([26f5212](https://github.com/this-is-tobi/rta/commit/26f52121398dd446bcbfe5fe866dbfd734ae8d78))
* **tui:** carry a tile over only when it asks the same thing ([f18f678](https://github.com/this-is-tobi/rta/commit/f18f678fb89e577dfbd54afe595869df5b8a7c91))
* **tui:** keep a record in its place when the cursor comes to it ([0613762](https://github.com/this-is-tobi/rta/commit/06137624b292488410e83eea0bbb628f26ddf581))
* **tui:** never start a tile's run while its last one has not come back ([b6f8f25](https://github.com/this-is-tobi/rta/commit/b6f8f255f42c8ae6a54663f8c24965c1bf464849))
* **tui:** show that a read needs a grant once a profile names its connection ([348f187](https://github.com/this-is-tobi/rta/commit/348f1877814cceeafd2c93d95a1f19c9f1a00386))
* **tui:** the command list's columns stay where they are as it scrolls ([04e5864](https://github.com/this-is-tobi/rta/commit/04e5864c537dbdb9b603f98ca4809de4fa54f041))
* **usage:** the token totals are never written larger than they are read ([797028f](https://github.com/this-is-tobi/rta/commit/797028f9ff5ea758205dab2cdae23e17c13c09f1))


### Performance Improvements

* **cli:** draw the row under a highlight without the rest of the list ([72a6d0e](https://github.com/this-is-tobi/rta/commit/72a6d0e4494deaefb0d0135ca18bea86bd95df0a))
* **tui:** draw the row the cursor comes to and not the whole list ([805e816](https://github.com/this-is-tobi/rta/commit/805e816a88fb6bbf683599d234cf44b82bb292da))
* **tui:** keep a list's drawing when its pane takes or gives up a line ([6b7cc9e](https://github.com/this-is-tobi/rta/commit/6b7cc9eb616a8780dcae04a33c70835ac5e4f552))


### Code Refactoring

* **cli:** draw a row of a grid in a function of its own ([2ee0f50](https://github.com/this-is-tobi/rta/commit/2ee0f5095f2fb39dfbbddb4a1d5c5305fd74484a))
* **hook:** keep what rta knows of each AI client in one registry ([e1ce790](https://github.com/this-is-tobi/rta/commit/e1ce7907f77e834ca196d871d6c92739ddc45a1e))
* **mcp:** read registrations and client files from the one registry ([7e3b45e](https://github.com/this-is-tobi/rta/commit/7e3b45ebc4f38628730bedba744bcf196d3ec542))
* **toolcall:** one function says what an agent needs for a capability ([b9eb7c0](https://github.com/this-is-tobi/rta/commit/b9eb7c0217d76d4ad155eae225821c0a5b0c8568))
* **usage:** read each CLI's plan and history through the one registry ([6a89b53](https://github.com/this-is-tobi/rta/commit/6a89b533d4b23f2772ab9ee3d8a80d3b8258a25e))

## [0.77.0](https://github.com/this-is-tobi/rta/compare/v0.76.0...v0.77.0) (2026-12-22)


### ⚠ BREAKING CHANGES

* **sdk:** a request made with the client of Service.HTTPClient to another host than the one in url fails as <ns>.proxy.tls when an https:// proxy would carry it beside ca-file, tls-server-name, cert-file or a certificate trusted on first use.
* **sdk:** Service.HTTPClient refuses an https:// proxy beside cert-file as <ns>.proxy.tls, for a Service with ClientCert that is reached by a URL.
* **sdk:** RedirectRefusal.Refusal reads the value of the setting it is given from the request, and offers a url with its base path, or none when the redirect does not say it. A setting that holds no url is offered none, and so is a call that did not go to the address it holds. A To that a plugin gave a path is offered as it is.
* **sdk:** Service.Target refuses an address or a host that holds a user, a password, a path, a query or a setting beside it, and a host that holds a scheme, as <ns>.address.invalid and <ns>.host.invalid, and a url that holds a setting beside its host as <ns>.url.invalid. The path of a socket is still taken for a host. The message of every <ns>.url.invalid, <ns>.address.invalid and <ns>.host.invalid names the setting and no longer the value.
* **sdk:** Service.Refusal answers a failed TLS handshake with an https:// proxy as <ns>.proxy.tls, where it answered <ns>.tls.untrusted, .tls.changed, .tls.name or .tls.rejected, and with no chain to trust. It leaves no failure on the way to a proxy to the plugin: a handshake that failed with no verdict on a certificate has the same code, and a dial that no other code names is <ns>.conn.failed.
* **yamlguard:** a config, a policy, a list of servers or a plugin's manifest with more than one YAML document is refused. Before, only the first one was read. Put what they say in one document, and split a config with config.d.
* **debug:** a text over 1 MiB given as an argument is refused, and one that makes more than 50000 rows is explained up to there.
* **codec:** codec.jwt refuses a token of more than 1000 signatures or recipients, and codec.jwt and codec.jwk a key set of more than 1000 keys.
* **codec:** a mapping's own key overrides the one a merge key gives it, where the document was refused for giving it twice. An alias inside the value it names, and a list or a mapping used as a key, are refused. Numbers keep the digits they were given when they are written as YAML.
* **yamlguard:** a YAML file is refused when it nests lists and mappings more than 1000 deep, holds more than 500000 words and marks or more than 100 documents, has more than 1000 blank lines in a row, gives a name twice on its own in braces, leaves out more than 1000 values of aliases, of tags or of ? keys, has a tag like !!str before an anchor or another tag with no text after the two on that line, or has text beside the `...` that ends a document. The refusal of a limit names it and what to change.

### Bug Fixes

* **audit:** check an https:// proxy instead of inspecting it ([3dee0e4](https://github.com/this-is-tobi/rta/commit/3dee0e4ff1d59a828b924fcf3bba807434eaadf9))
* **cli:** say once that the config file cannot be read ([e5b6d6e](https://github.com/this-is-tobi/rta/commit/e5b6d6ef7827ac7a232f76dd582e535502f92836))
* **codec:** codec.data gives a yaml !!binary value as its base64 ([f4f8af3](https://github.com/this-is-tobi/rta/commit/f4f8af3f0ee84c85d852d620233d749f7b7f6d08))
* **codec:** codec.data stops at its bounds while it reads and writes ([b21362b](https://github.com/this-is-tobi/rta/commit/b21362bf9a189ade4cffec1905d97cf574576111))
* **codec:** codec.jwt and codec.jwk bound the entries they read and what a refusal repeats ([eeb4333](https://github.com/this-is-tobi/rta/commit/eeb43338277011e4d6e940191b7aaa0347c929db))
* **debug:** debug.ansi holds an argument to the bound of a pipe, and its rows to one of their own ([1c3a72c](https://github.com/this-is-tobi/rta/commit/1c3a72c1345ace140d89ce2a656b66982a157147))
* **http:** a request that stopped at the proxy is said to have stopped there ([167db76](https://github.com/this-is-tobi/rta/commit/167db76c9a98878084edf3e42da5c5c1c629b817))
* **plugin:** name the host whose answer ended a download ([3d67257](https://github.com/this-is-tobi/rta/commit/3d67257c9f51511574a4f5ce11c493262b36670a))
* **policy:** cut a long name in what a policy or a role is refused with ([4bc7e89](https://github.com/this-is-tobi/rta/commit/4bc7e898449b5921185ad01dc083bc03f0f1a073))
* refuse an answer with a header that does not parse without quoting it ([44cad85](https://github.com/this-is-tobi/rta/commit/44cad855696e973fee460ca0e9dbf71d5513bb84))
* **sdk:** give the whole url a refused redirect leads to, or none ([289fa6b](https://github.com/this-is-tobi/rta/commit/289fa6b7b680d3eadd6b0e0da473b9c6fbd6ea93))
* **sdk:** know nginx's and Apache's answer to plain HTTP on a TLS port ([85f29c2](https://github.com/this-is-tobi/rta/commit/85f29c2fc2ce2b67f2625e9f58f153c01a0ad7f9))
* **sdk:** name the proxy that the failed request went through ([e0d2059](https://github.com/this-is-tobi/rta/commit/e0d2059d9899d9e00ee7bd1ac2871b621bdb5fe6))
* **sdk:** refuse a redirect to an address that does not parse without quoting it ([d0d0d9c](https://github.com/this-is-tobi/rta/commit/d0d0d9c08666ea7c5e58a472078ed2d4d7e32561))
* **sdk:** refuse a setting that cannot be used without repeating it ([b4ca9f8](https://github.com/this-is-tobi/rta/commit/b4ca9f899b609d747e80f70ddc65d8883eafe0f1))
* **sdk:** refuse an https:// proxy beside a certificate trusted for the server ([23d191d](https://github.com/this-is-tobi/rta/commit/23d191d756b0b354a20e86f0bbc8ac36be563056))
* **sdk:** refuse an https:// proxy beside a client certificate meant for the server ([d9521cd](https://github.com/this-is-tobi/rta/commit/d9521cd06b10d525644121f918b5afd01ff8cc5c))
* **sdk:** refuse an https:// proxy for whichever host a client calls ([d5f42a1](https://github.com/this-is-tobi/rta/commit/d5f42a1e918e25aa3362d7879fb5d6d6ffc3118c))
* **sdk:** say that an https:// proxy's certificate is the proxy's ([96ba663](https://github.com/this-is-tobi/rta/commit/96ba6631141eef7b9d3e617ed6c90d1d2897928d))
* tell a failed request without the address a redirect sent it to ([3bd20cc](https://github.com/this-is-tobi/rta/commit/3bd20ccf7c532338dd2d7f479e92956c3fd0f5b9))
* time.at and codec.hex quote the start of a value they refuse ([b462d87](https://github.com/this-is-tobi/rta/commit/b462d87d4e289eadaeb9802653da31f2af650bc0))
* **yamlguard:** judge a YAML document before the parser runs ([671f0a2](https://github.com/this-is-tobi/rta/commit/671f0a2c3bb759ac7f1b30904d17bfb01aec4d5b))
* **yamlguard:** refuse a file that crashes the YAML parser ([2166fbd](https://github.com/this-is-tobi/rta/commit/2166fbd2c74a6a457372a32af5bc17e20d38162d))
* **yamlguard:** refuse a file that holds a second YAML document ([afaf4d4](https://github.com/this-is-tobi/rta/commit/afaf4d473d3fd88d18e34f9f9c76b6723ebde9e5))

## [0.76.0](https://github.com/this-is-tobi/rta/compare/v0.75.0...v0.76.0) (2026-12-22)


### ⚠ BREAKING CHANGES

* **agent:** in the machine formats, the rows `but`, `grant` and `next` of the answer of `rta agent approve` are gone. What they said is in `warnings`, with a code: `agent.approve.locked` for a lock, and the code of the refusal for a grant that was not issued.
* **agent:** a call parked by an earlier rta reads as rewritten in this one, and the other way round, because the digest that binds an answer to its call now holds the credential. Restart the MCP servers after the update, by reconnecting their clients, and run the same release on both sides of an operator's --server.
* **consent:** a call parked by an earlier rta reads as rewritten in this one, and the other way round. Restart the MCP servers after the update, by reconnecting their clients, and run the same release on both sides of an operator's --server.
* **agent:** in the output of agent.session.show, the pair in order of the rule of two is now verdict, and the section is there for every session that made a call. It comes before what the session did, which moves the paths of the csv format. Its pairs untrusted, secret and outbound begin with how many calls did. The pair touched of what it did is gone: untrusted_calls, secret_calls and outbound_calls count the same. An asked call that rta's record says was refused or declined is counted and valued as that, and asked_failed no longer counts it. An outcome that was empty is no result or running, the timeline has a Call column, and the list's rule of two is followed by how many calls reached outward after the other two, or tried to.

### Features

* **agent:** say first whether a session broke the rule of two, and open its calls ([77aba39](https://github.com/this-is-tobi/rta/commit/77aba3986ea210c53cfef853c75abf590f023696))
* **agent:** say which credential a waiting call came with ([47340d7](https://github.com/this-is-tobi/rta/commit/47340d73980d522009353408f9121dd8715d7819))
* **hook:** keep the line of a script that does something ([a5dc049](https://github.com/this-is-tobi/rta/commit/a5dc04913d2b6423cd6975df0440c61d2bc8498e))
* **hook:** say what a shell line does and which part of it touched something ([8cbea6c](https://github.com/this-is-tobi/rta/commit/8cbea6c4e16ec59ecd5ea994e9fff0fc479c2916))
* **plugin:** say which layer a resolved value came from ([8db6fa7](https://github.com/this-is-tobi/rta/commit/8db6fa73db7303dd66611493e07caceb3dafa51c))
* **tui:** draw a form a box to a row ([52bbb21](https://github.com/this-is-tobi/rta/commit/52bbb2138a24d36d54febc1b1d308296efcfffcf))
* **tui:** draw the palette editor as the forms are drawn ([79deb07](https://github.com/this-is-tobi/rta/commit/79deb078bfb4bc73cdb1e3a8871198cb5b4e184b))
* **tui:** put the cursor in the box that is clicked ([432066c](https://github.com/this-is-tobi/rta/commit/432066c2515db850aa52a3a120b33a38f3d34eb4))
* **tui:** say beside a box who filled it ([bc7e655](https://github.com/this-is-tobi/rta/commit/bc7e65583b04c9e021023e0ec2a5a4522027e97d))
* **tui:** say what a form refuses under the box it is about ([be4656d](https://github.com/this-is-tobi/rta/commit/be4656d7058dfe1751c6cbf7cfd2841fc8308a52))
* **tui:** say what tab and the arrows do in a box in the footer alone ([8d2e883](https://github.com/this-is-tobi/rta/commit/8d2e883fbb4364a5360a508cab9c1e269a1f49b0))


### Bug Fixes

* **activity:** count a torn line that may have been a session's own ([7db690b](https://github.com/this-is-tobi/rta/commit/7db690b49a95d7c9fece3fe5ba6c9cc5165d35a9))
* **activity:** keep the result of a call that was interrupted with it ([ef5c943](https://github.com/this-is-tobi/rta/commit/ef5c9430a42b7c9fae7c54875906cf7db0d004ff))
* **activity:** say that a session resumed after its end is running ([ef14ec4](https://github.com/this-is-tobi/rta/commit/ef14ec44790618d82c5c3144ea9f47fbf0240450))
* **agent:** date the end of a session that ran past midnight ([648491d](https://github.com/this-is-tobi/rta/commit/648491d56b6bc103d8cd4a204bbc7a88afeff90d))
* **agent:** give a row of rta's record to the call that was answered ([bc11015](https://github.com/this-is-tobi/rta/commit/bc11015b928526592d71b20f231b47b729b4966a))
* **agent:** grade a call rta refused as refused where a rule asked about it too ([ea6a8d4](https://github.com/this-is-tobi/rta/commit/ea6a8d4f2557a78ceb1e3d810fa8d5203212f5bb))
* **agent:** read the latest session from its first call ([ba5b47c](https://github.com/this-is-tobi/rta/commit/ba5b47cbd6c974f41bcdec5fd369ca8b5cfb5c5e))
* **agent:** say who asked where a shell completes the id of a waiting call ([9246654](https://github.com/this-is-tobi/rta/commit/9246654421fa76009423492382f3510ceffcb007))
* **agent:** show enough of a Codex session's id to name it ([007dc30](https://github.com/this-is-tobi/rta/commit/007dc303b3aa8ade3140817327de63983ad8667a))
* **agent:** warn of what an approval could not do ([8397093](https://github.com/this-is-tobi/rta/commit/839709328d5245d722618c3e0ccf751fbb38939c))
* **consent:** bind an answer to the order a call names its records in ([0eb47af](https://github.com/this-is-tobi/rta/commit/0eb47afb11dee1591726289233a75cb1285d3db8))
* **consent:** write every field of a waiting call's digest with its length ([c7988be](https://github.com/this-is-tobi/rta/commit/c7988be3a4c527c19077bf0c65807df32f41d35d))
* **hook:** judge the command after zsh's noglob and nocorrect ([ba12d33](https://github.com/this-is-tobi/rta/commit/ba12d33d1f7d12233475938f867290fcf44704b8))
* **hook:** keep the first line of a command that says something ([c837685](https://github.com/this-is-tobi/rta/commit/c83768582090279d19ce7b3f8e4e4d0ea75752f4))
* **hook:** read the escapes of a $'…' string as the shell does ([b33c557](https://github.com/this-is-tobi/rta/commit/b33c5577debc28b90dd696d19b559a035912abf3))
* **lock:** hand on a command that lifts the lock where it stands ([d582453](https://github.com/this-is-tobi/rta/commit/d5824530f851e935aadccafe9a1e0f1505d8c650))
* mask a credential in a quoted argument, and past a quote in it ([bbdd429](https://github.com/this-is-tobi/rta/commit/bbdd4298facaa6693efbcc05815c8ad92f20c143))
* **operator:** name the locks that hold a call approved over the channel ([4ecfd95](https://github.com/this-is-tobi/rta/commit/4ecfd95ba10be22d985f8b669766e2862c6ce817))
* **render:** grade a status by the word its producer declared ([68a7756](https://github.com/this-is-tobi/rta/commit/68a7756de503c3c6121f5bb39851ced778769866))
* **render:** tell rows apart by their first column too when a table is cut ([68821d3](https://github.com/this-is-tobi/rta/commit/68821d383504a97f334445b21c71268d958760a9))
* **tui:** do not end when a key moves along a list whose filter finds nothing ([c942cf5](https://github.com/this-is-tobi/rta/commit/c942cf5bf5f64815a3c2c3db7c10fcc3a9c166ef))
* **tui:** fill in the lock form from a waiting call's own page ([fba7a3e](https://github.com/this-is-tobi/rta/commit/fba7a3e624e436637613b809b2a8f01b8ab26c92))
* **tui:** keep a form where it is when the bar says something ([35191af](https://github.com/this-is-tobi/rta/commit/35191af65c5307a8e6fe0772defac0102a648212))
* **tui:** keep in a form the value a file holds, and who holds it ([25a26a5](https://github.com/this-is-tobi/rta/commit/25a26a5463095c66c6752e5d341b46b178d968dc))
* **tui:** keep what was typed in a connection whose save is refused ([a52f142](https://github.com/this-is-tobi/rta/commit/a52f14224d51ca57257f05d8cef0a3a2e6ff796e))
* **tui:** let go of a filter that found nothing when a key goes on from it ([5705760](https://github.com/this-is-tobi/rta/commit/570576001142da3197e33ec5591a039a36801f71))
* **tui:** name nobody for a call to a server that was given no name ([c75d5cf](https://github.com/this-is-tobi/rta/commit/c75d5cfe3555368500a4098af4b83c198327b35f))
* **tui:** offer the lock of each name a waiting call came with ([fee3f50](https://github.com/this-is-tobi/rta/commit/fee3f50e3c01cdfc3f8a085deff92213472489ec))
* **tui:** open a list of several answers at the option its cursor is on ([8731faa](https://github.com/this-is-tobi/rta/commit/8731faa256e11255ffce6f848d6b711b957aae31))

## [0.75.0](https://github.com/this-is-tobi/rta/compare/v0.74.0...v0.75.0) (2026-12-22)


### ⚠ BREAKING CHANGES

* **plugin:** a plugin with a safety class or an input type this rta does not know loads without that capability, where it was refused whole. The code plugin.dev.unknown is gone: rta plugin dev reports plugin.declaration.unknown.
* **plugin:** a plugin built on an older SDK whose handler returns no view sends a view with no kind, which this rta reads as an answer it does not know. Building the plugin again on this SDK settles it.

### Features

* **agent:** mark the hour it is now on the usage page ([0604143](https://github.com/this-is-tobi/rta/commit/06041439b4643dca9b404c3e2f9a411302247a25))
* **cli:** doctor notes a plugin that declares more than this rta reads ([3078d9e](https://github.com/this-is-tobi/rta/commit/3078d9e7021d5562d7c4c8b35bd1546af638d928))
* **cli:** say when and how long ago in a row's record ([47b8c82](https://github.com/this-is-tobi/rta/commit/47b8c826c831711c9e94b193c5946cfc7e86803c))
* **format:** give a distance, a countdown and a moment one spelling each ([822a7ac](https://github.com/this-is-tobi/rta/commit/822a7ac9443f39766e87bf25698a80c5833ccd6f))
* **plugin:** a capability this rta cannot read whole is refused by name ([15f892f](https://github.com/this-is-tobi/rta/commit/15f892fd6eeadc341c4e70f44682b948c7d57258))
* **plugin:** a declaration names the restrictions a host has to know ([24bf538](https://github.com/this-is-tobi/rta/commit/24bf538316e380c59be9a104f16ac60a8781bc3d))
* **render:** draw a line chart as wide as the terminal ([25b2155](https://github.com/this-is-tobi/rta/commit/25b2155f0e2b545eeaab30c900a21c7596f733fd))
* say a time the same way in every command ([75a0d3c](https://github.com/this-is-tobi/rta/commit/75a0d3cab95b30a7acf2ec5de3b033ec2977d349))
* **view:** point at one cell of a heat chart ([f70f7bc](https://github.com/this-is-tobi/rta/commit/f70f7bc52b054929015d0a2c565474a9f6d8db8a))
* **view:** write a distance as its moment wherever it is read later ([620dac8](https://github.com/this-is-tobi/rta/commit/620dac8f6b199bbf6d3a36906e344a7ea12b0639))


### Bug Fixes

* **agent:** do not say would again under Would Do in the queue ([f2e56a4](https://github.com/this-is-tobi/rta/commit/f2e56a403a59002b20401a646e841e76813e40e5))
* **agent:** keep the id and the preview of a waiting call in a narrow queue ([48af70e](https://github.com/this-is-tobi/rta/commit/48af70e5d78343cefc4229b5e98b51215e6b61ac))
* **agent:** say that a waiting call reveals a value, not that it writes ([610494c](https://github.com/this-is-tobi/rta/commit/610494c80ec8ed8ec7f6785f2408e1e18c012ca1))
* **agent:** say which models the by-day chart leaves out ([002fd94](https://github.com/this-is-tobi/rta/commit/002fd947f5d81d321e572dbd9b773ea9982b060b))
* **agent:** show the whole record of a waiting call in the queue ([83b97ee](https://github.com/this-is-tobi/rta/commit/83b97eed05e8d771b7905370eb7f9d742edb599d))
* **cli:** a page names a few of a plugin's refused capabilities and counts the rest ([da21bf7](https://github.com/this-is-tobi/rta/commit/da21bf716b36f8a93f7570604e918c706650ed45))
* **cli:** explaining a refused capability says why when another one is under its ID ([761ec35](https://github.com/this-is-tobi/rta/commit/761ec3579f3ab8f12656ba053eb6e27b08421602))
* **cli:** give every field to a machine format the config file chose ([e061008](https://github.com/this-is-tobi/rta/commit/e061008230a439790042836c2bdf9a8225054e57))
* **cli:** markdown writes a section that is an error ([b67cd09](https://github.com/this-is-tobi/rta/commit/b67cd0953c327acec14313d45547170f60215a97))
* **cli:** no command is advised that a refused capability would refuse ([31715b4](https://github.com/this-is-tobi/rta/commit/31715b4dce43ebb36b97b8b22dda7660a9ed3f3f))
* **cli:** the install receipt names a capability that has keys to configure ([70bee20](https://github.com/this-is-tobi/rta/commit/70bee207630c8f0aeaff3136c1318aa7958e27b9))
* **hook:** show the whole of what to do next in rta hook status ([70a892a](https://github.com/this-is-tobi/rta/commit/70a892aa077891420b9f2aeebbe7746a2c7320e2))
* keep the text after an escape sequence that is never closed ([3366fd7](https://github.com/this-is-tobi/rta/commit/3366fd76650a8008576377f3a5709b28fd642d89))
* **note:** give up when a note was written before anything else in a narrow list ([36eaa17](https://github.com/this-is-tobi/rta/commit/36eaa17c8b304b4eda93a3194c7786e1c947f5bc))
* **plugin:** a key renamed to one a refused capability reads is told its new name ([9b3a396](https://github.com/this-is-tobi/rta/commit/9b3a39632706df7bd785be758a0b14d47528f3d1))
* **plugin:** a manifest with a claim a newer rta may know says to upgrade ([ef368ab](https://github.com/this-is-tobi/rta/commit/ef368ab20f83ae1dcf513b7e10d301814a764b25))
* **plugin:** a restriction this rta cannot read that changes is told and held ([c73c8a9](https://github.com/this-is-tobi/rta/commit/c73c8a9d79dc3507286f474777b8e27ec53d9dda))
* **plugin:** an answer in a form this rta does not know is a failed call ([f6cb18c](https://github.com/this-is-tobi/rta/commit/f6cb18c316198754b12c91da5a749ab6190eef9e))
* **plugin:** an error a handler hands back as its view is the call's failure ([f63e491](https://github.com/this-is-tobi/rta/commit/f63e4917d0bfbba57529942331ce5090a495d094))
* **plugin:** the upgrade diff keeps the program a refused capability runs ([00cadff](https://github.com/this-is-tobi/rta/commit/00cadffd80e0eeb7292831d7046c578d4a51e33c))
* **render:** cut a graded cell between its phrases, never inside a word ([489cebd](https://github.com/this-is-tobi/rta/commit/489cebd04eb6bee9f6b6282751775883f7fc0e3b))
* **render:** give up an id only by a priority of its own ([2ac55a8](https://github.com/this-is-tobi/rta/commit/2ac55a8a39d26c0e4ad1e8ce9519101125c0c44b))
* **render:** keep a short figure beside long text on a wide line ([2a619a0](https://github.com/this-is-tobi/rta/commit/2a619a0531f7cdabcffef78f72a0a8d1f344d909))
* **render:** keep what tells two rows apart when their values are cut ([d709557](https://github.com/this-is-tobi/rta/commit/d7095570ba8fee61245724310a243c280ccecb9a))
* **tui:** a stated tile of a refused capability is drawn with its refusal ([d3eec54](https://github.com/this-is-tobi/rta/commit/d3eec545911eb19a23642d953a5421933d1c9042))
* **tui:** leave a list where it is on the screen when it is read again ([2d62779](https://github.com/this-is-tobi/rta/commit/2d627796b5b30d5afdb05ee2cd686214d2c0ffc6))
* **tui:** open a log on its newest row, and let a live one be read back ([95e29d0](https://github.com/this-is-tobi/rta/commit/95e29d03455ea5424f1fb41776772f28b6efa237))
* **tui:** the plugins pane says what of a plugin is refused beside a missing access ([d2ac080](https://github.com/this-is-tobi/rta/commit/d2ac080259af7eb02680b98e552cb00d59e74e97))
* **tui:** turn a page without passing over what is on it ([25337f4](https://github.com/this-is-tobi/rta/commit/25337f488cb4b56c7af2be5cc877c68017d50b50))
* **usage:** price Claude Opus 5.6 and Claude Sonnet 5.6 ([0c7af73](https://github.com/this-is-tobi/rta/commit/0c7af731991025390bfc240078d76cc16634a71e))


### Performance Improvements

* **credname:** build the table that folds a name once ([198b5f6](https://github.com/this-is-tobi/rta/commit/198b5f64bd8deb13adb646e871a39e84b06a4b85))

## [0.74.0](https://github.com/this-is-tobi/rta/compare/v0.73.0...v0.74.0) (2026-12-22)


### ⚠ BREAKING CHANGES

* **mcp:** one answer to a parked call runs one call. The identical calls waiting beside it are refused with the new code core.consent.spent, where every one of them used to run.

### Features

* **agent:** say how many identical calls wait before one is approved ([a1f1518](https://github.com/this-is-tobi/rta/commit/a1f1518f2549e1acac00d7d619457e52b1364521))
* **hook:** say when a call was read in part ([dffad6e](https://github.com/this-is-tobi/rta/commit/dffad6ec9fa26f060f7fe4b394522357e8dc5273))
* **plugin:** reserve z and Z, the keys that fold ([dbc0368](https://github.com/this-is-tobi/rta/commit/dbc03680a147e413615f2dff29889e85312165c6))
* **render:** draw a section of a page as its heading alone ([3d5edc8](https://github.com/this-is-tobi/rta/commit/3d5edc86160a28f6d5d3220512db70b077c060cd))
* **tui:** fold the sections of a result page ([04bd93f](https://github.com/this-is-tobi/rta/commit/04bd93f0d0d34dcb3e5de02a42685997b8cf4b61))
* **tui:** go to what needs attention with ! and from the command list ([bf39eb4](https://github.com/this-is-tobi/rta/commit/bf39eb4331ff5344ba564821d155b1b0edcbbf1d))
* **tui:** keep a tile from getting shorter while the screen is up ([144cf48](https://github.com/this-is-tobi/rta/commit/144cf48a07e043b168a3baab9b8c05fde46b17b4))
* **tui:** lead the dashboard with what needs attention ([8bc650e](https://github.com/this-is-tobi/rta/commit/8bc650e8868ad0c18619b88335b6781e448816a9))
* **tui:** open a tile's page on the row the attention line named ([1586440](https://github.com/this-is-tobi/rta/commit/1586440328b878f80956345582f179fc07644b9b))
* **tui:** pack tiles in columns and cap their height ([8617947](https://github.com/this-is-tobi/rta/commit/86179475fb6ad068fe5fd2433d8965efce23caf5))
* **tui:** scroll the dashboard by lines, from one list of what is on it ([5c44d5e](https://github.com/this-is-tobi/rta/commit/5c44d5e6ff3e46fa3f5b867a1a677b9875d0487d))
* **tui:** the key that approves says how many identical calls wait ([bc0ab96](https://github.com/this-is-tobi/rta/commit/bc0ab96e4162a0b45e5b8685daa9b0e0cb28665e))


### Bug Fixes

* **agent:** issue the grant of a --ttl answer before the call is released ([4a81fd4](https://github.com/this-is-tobi/rta/commit/4a81fd42de197ef803e59f4c3d58e0326537f7dc))
* **audit:** read Copilot CLI's servers where COPILOT_HOME puts them ([8d0ae46](https://github.com/this-is-tobi/rta/commit/8d0ae4607fdffb1cab92e38223c15c5d159aa516))
* **cli:** draw a chart whatever its figures are ([c192649](https://github.com/this-is-tobi/rta/commit/c192649f7c50b314e025ac44822217ef22461bf2))
* **cli:** give a chart's scale the decimals its lines need to differ ([ad7473d](https://github.com/this-is-tobi/rta/commit/ad7473d2a54e5305711df98c145a192a5b8ff5ba))
* **consent:** park one question for identical calls that arrive together ([3f3d69a](https://github.com/this-is-tobi/rta/commit/3f3d69af7cc56f98e649b8c8bfac8c480c0c4dec))
* **hook:** clean what a rule quotes of a call before a CLI prints it ([4b85064](https://github.com/this-is-tobi/rta/commit/4b8506464c5e6e6f2179bb80251764b3bfa86c33))
* **hook:** judge a call on the whole of what its CLI sent ([b5c45f4](https://github.com/this-is-tobi/rta/commit/b5c45f45dea0dbcd8d502db013cd0857ed97b4f4))
* **hook:** judge a call whose event is too large to read whole ([9f7fdec](https://github.com/this-is-tobi/rta/commit/9f7fdec1d43923f11d355debf7b8f7b13f890ceb))
* **hook:** read a script of many lines as a shell reads it ([3e6af72](https://github.com/this-is-tobi/rta/commit/3e6af72a32b460b00d45177b063b50fbfdf9188a))
* **mcp:** one approval releases one of the identical calls that wait ([6179af9](https://github.com/this-is-tobi/rta/commit/6179af94e537a7d20074aa0839ae21ce3e69f8ef))
* **net:** ping waits for every probe it was asked for, and says when it was cut ([c2e6d51](https://github.com/this-is-tobi/rta/commit/c2e6d510bed71f7d63042b1ce6483807d57fe76b))
* **tui:** ask the tiles again when the environment is switched off ([d19c10f](https://github.com/this-is-tobi/rta/commit/d19c10f7b64d37035e64145bad212041ce3a55e3))
* **tui:** drop a tile's answer that was asked for before the environment changed ([dd70e6e](https://github.com/this-is-tobi/rta/commit/dd70e6ea5dafc7cd606f426aae90b93149ee0025))
* **tui:** never run a tile on the base configuration while its environment is bound ([3a5aa0a](https://github.com/this-is-tobi/rta/commit/3a5aa0a198bff2528e919c44c550f841a8d2e534))
* **tui:** open a page of sections at its top ([43a3c9c](https://github.com/this-is-tobi/rta/commit/43a3c9cb6bb8ad006a5ab6cd04aa88526a3037a2))
* **tui:** say how to answer a call from a tile whose own key is w ([b496765](https://github.com/this-is-tobi/rta/commit/b496765c3028d6a48b0c1a7f822cbff6df0997ad))
* **tui:** say once how many rows a cut tile is missing ([26f2dbb](https://github.com/this-is-tobi/rta/commit/26f2dbbf78a922c6267caec2bf505bb291a2e4bf))
* **tui:** say whose answer a tile shows after an environment switch ([a4f9563](https://github.com/this-is-tobi/rta/commit/a4f9563697ed55c0bbb656592a375b41fa468a03))
* **tui:** stop at the ends of the command list instead of crashing ([4a20493](https://github.com/this-is-tobi/rta/commit/4a204934f7b22accaaa0896a46fe566852dbbb24))


### Performance Improvements

* **agent:** count and verify the record in one walk for a scrape ([2484760](https://github.com/this-is-tobi/rta/commit/24847608c8f942fd452207c9c14fcc02e35f5a3f))


### Code Refactoring

* **app:** fill the plugin scaffold's files without text/template ([5aa67e8](https://github.com/this-is-tobi/rta/commit/5aa67e8cbdee5646b2c40dad1c7b6c52acf6628b))
* **tui:** ask the declaration which kv capabilities reveal a value ([ddcb4dd](https://github.com/this-is-tobi/rta/commit/ddcb4dd21bcd6c52a20d1bb286ef080238eceeaf))
* **tui:** give the words of a waiting call from one function ([1d2b733](https://github.com/this-is-tobi/rta/commit/1d2b733e5e16cd6c4c822193cf2fdd2cd0d893e0))


### Dependencies

* leave grpc's request tracing out of every binary that ships ([ef17e04](https://github.com/this-is-tobi/rta/commit/ef17e04f95e2a77fc7e5390658eee661c98084f6))

## [0.73.0](https://github.com/this-is-tobi/rta/compare/v0.72.0...v0.73.0) (2026-12-22)


### Features

* --columns narrows every table of an answer ([7040b40](https://github.com/this-is-tobi/rta/commit/7040b408939ad0b18278cfee393718cd6c7b020a))
* **agent:** open one call of the record by its number ([9f68619](https://github.com/this-is-tobi/rta/commit/9f6861998648ecc2c0d7d5c8fd29f100c4ed0dbe))
* **doctor:** say a row that needs reading whole, and fold the checks that passed ([58d919b](https://github.com/this-is-tobi/rta/commit/58d919b60be490c19653ea0ec03ca398830ae875))
* **grant:** offer revoke and renew before allow on the grant roster ([415e1d6](https://github.com/this-is-tobi/rta/commit/415e1d6e7dadbd38f81826b913c686951996620c))
* **plugin:** let a capability name what it shows ([042691c](https://github.com/this-is-tobi/rta/commit/042691c5682736652e9a49c058f1669346e50801))
* **recent:** keep the runs a person made from a form ([d54cae0](https://github.com/this-is-tobi/rta/commit/d54cae044965c713a81f1a05b3366495fe06ca32))
* **render:** draw a row whole, for the inspector ([fe80f79](https://github.com/this-is-tobi/rta/commit/fe80f7919d51dd6794b42338bec9041223b78e24))
* **render:** fit a table to a tile ([426603d](https://github.com/this-is-tobi/rta/commit/426603db7fb095ec5e70c3f0916f1a50b5f74ae7))
* **render:** mute labels and grade the verdict word alone ([08d9f97](https://github.com/this-is-tobi/rta/commit/08d9f97dd319767818d06854440d14528b0ed0b2))
* **render:** narrow a table to the columns asked for ([b563a1d](https://github.com/this-is-tobi/rta/commit/b563a1d285dca50d8b4bb10302f4d0ddfce077e4))
* title the built-in overviews, and search by title ([ae863e1](https://github.com/this-is-tobi/rta/commit/ae863e1fe5b7cd7e507834f955fcaf9b5f1074b7))
* **tui:** choose a table's columns with C ([9cfcdfb](https://github.com/this-is-tobi/rta/commit/9cfcdfbd43d4e3c50f69f406431361de27baf45c))
* **tui:** copy one field of the inspected row ([dd52167](https://github.com/this-is-tobi/rta/commit/dd52167e100e4a0d6f45578a23e9767e52fd9536))
* **tui:** ctrl+k opens a list of every command ([936e2e7](https://github.com/this-is-tobi/rta/commit/936e2e757a2a1f986f1e85067c6bb37975cc332c))
* **tui:** describe sort and wrap in the command list ([f47634e](https://github.com/this-is-tobi/rta/commit/f47634ef2e1b2bf422d420c437b875b9e87358dc))
* **tui:** filter a result's rows as you type ([2559ea7](https://github.com/this-is-tobi/rta/commit/2559ea7208db2de110eb13cc0e35bdf3a108bd4a))
* **tui:** head a tile with its grade, its title and the word for how it is ([20ff6de](https://github.com/this-is-tobi/rta/commit/20ff6def26775decebb8e94b52dbc2254f516b0d))
* **tui:** inspect a row beside the list or over it ([ec0f351](https://github.com/this-is-tobi/rta/commit/ec0f351c7e42842adfd42050a696885716763940))
* **tui:** keep a list one line a row on a narrow terminal ([db14735](https://github.com/this-is-tobi/rta/commit/db147358ffc40ab034987f3e035bc9724e9b8795))
* **tui:** keep the runs sent from a form opened by name ([1ac2cc8](https://github.com/this-is-tobi/rta/commit/1ac2cc8e8e93fd11a51d22efa90d8831c62c4e8a))
* **tui:** read the graded facts of a tile's answer once, as it arrives ([8daada6](https://github.com/this-is-tobi/rta/commit/8daada622c50622bb93df98ecf87b00d9604c8fb))
* **tui:** reopen recent runs from the command list ([f967730](https://github.com/this-is-tobi/rta/commit/f967730d470bd0642a9879215b11ebb9748e7266))
* **tui:** say what a cut tile left out, and leave out a status line that repeats ([32b2e97](https://github.com/this-is-tobi/rta/commit/32b2e97f9a6966ffa3439e9ef7067fa8099fcbcb))
* **tui:** select a row with a click, and open it with another ([2be16d7](https://github.com/this-is-tobi/rta/commit/2be16d77370013765a298ddd95c9a34ad947fecb))
* **tui:** show five hints in the footer ([73b6613](https://github.com/this-is-tobi/rta/commit/73b661345223ecd96c43eb98a0f9e79601726413))
* **view:** write a cell's value beside its text, where it says more ([32558a1](https://github.com/this-is-tobi/rta/commit/32558a1461bf3b1c34b5a488255f8545c36a82eb))


### Bug Fixes

* **recent:** keep and offer no value that has the shape of a token ([b85ffd0](https://github.com/this-is-tobi/rta/commit/b85ffd0240e4c2a86af7c222e8b646bd4b1e895b))
* **render:** break a long path or URL between its segments ([f135a24](https://github.com/this-is-tobi/rta/commit/f135a24ee591f8a72016a61891ebd961548472ab))
* **render:** grade a state whose reason is on the line below it ([4734449](https://github.com/this-is-tobi/rta/commit/4734449114750540735deea43bde63eb3b76e81a))
* **render:** word the hidden columns note for one column too ([2071514](https://github.com/this-is-tobi/rta/commit/2071514360853afcadc8814b42373a671e4a8a82))
* **tui:** bring a list back as it was left when a row's key is cancelled or refused ([6563f19](https://github.com/this-is-tobi/rta/commit/6563f19e0bfa87bae4655d5eaa24ceb110310b0c))
* **tui:** go back from a row that opened its own capability ([4ade42d](https://github.com/this-is-tobi/rta/commit/4ade42ddd8a09470a35b89955c2e30fdc784a466))
* **tui:** never run a call whose form could not open ([5e29ce7](https://github.com/this-is-tobi/rta/commit/5e29ce702fcac135a5265a707d2b67c18caabe2d))
* **tui:** show and act on the cursor's row on a very short pane ([e9b84f4](https://github.com/this-is-tobi/rta/commit/e9b84f4855877e0987a981e870b43b82599b7272))
* **tui:** show every option of a form's multi-select field ([2d1e884](https://github.com/this-is-tobi/rta/commit/2d1e884ccfe09b9f365482cc1b24b1245d266ae3))
* **view:** value a duration as the seconds it is ([081f209](https://github.com/this-is-tobi/rta/commit/081f209bf0a823c2d625051dba48c1c2551d29e6))
* **view:** value a status whose reason is on the line below it ([ebd8343](https://github.com/this-is-tobi/rta/commit/ebd83434068ed666eadf6c3a4f54e1c3fe130e3d))


### Performance Improvements

* **render:** lay out a long table without per-row garbage ([f5f3cea](https://github.com/this-is-tobi/rta/commit/f5f3cea392768fd94ab8134c0e957ce583e2f5bf))
* **tui:** keep a tile's drawing until it answers again ([3527187](https://github.com/this-is-tobi/rta/commit/3527187965cd12faea9bca388ae1c90111f15e9a))


### Code Refactoring

* **recent:** ask what may be kept apart from what is worth offering ([4fb4f4e](https://github.com/this-is-tobi/rta/commit/4fb4f4e8948a5c62ea14d75c5894446d724f79a0))
* **tui:** keep any line of an answer over the pane ([dd937df](https://github.com/this-is-tobi/rta/commit/dd937dfe394be79b6b0ad5f500bee5b3791022b8))
* **tui:** list a view's offered actions and open the copy picker from one place each ([c1e3d60](https://github.com/this-is-tobi/rta/commit/c1e3d60b9823c3f7a02f873d5dd1a91a342ae179))
* **tui:** open the panes through methods a key and a command share ([3a8dfc5](https://github.com/this-is-tobi/rta/commit/3a8dfc514890852733df509ab3748bf2ecae31c3))
* **tui:** tiles drawn by the table engine ([bf0081b](https://github.com/this-is-tobi/rta/commit/bf0081b96fcc7b9fa6cf29613e098b02c9d27261))

## [0.72.0](https://github.com/this-is-tobi/rta/compare/v0.71.0...v0.72.0) (2026-12-21)


### Features

* **agent:** add the at API price row, a cost column and a session's usage ([4a86654](https://github.com/this-is-tobi/rta/commit/4a8665481452fb8f3831dee4859c15c13efd690d))
* **agent:** carry Copilot's credits and limit refusals on the overview's plans row ([4829a30](https://github.com/this-is-tobi/rta/commit/4829a305e7805621b8ae0ace18ec8293c26a57c2))
* **agent:** export token, cost and plan series ([a341479](https://github.com/this-is-tobi/rta/commit/a341479eb9db30188e163c817240aa1452e60e8f))
* **agent:** keep By day to the Spend total, and say what the tally could not read or save ([a7dba61](https://github.com/this-is-tobi/rta/commit/a7dba61970642858246ea2c94f0d0ba09330e889))
* **agent:** name each day on the usage page's by-day chart ([346228f](https://github.com/this-is-tobi/rta/commit/346228fc1c25461bd7ae539068c8948952915be2))
* **agent:** plan headroom on the overview and the agent usage page ([d0e8ee4](https://github.com/this-is-tobi/rta/commit/d0e8ee4e04269bceb98d8e726b9da42611f6c944))
* **agent:** show tokens and cost at API price on the usage page ([5145f4e](https://github.com/this-is-tobi/rta/commit/5145f4e695ea67f3240b2402bcb6a2ba6d9e40d8))
* **agent:** show when the model calls were made on the usage page ([93c0927](https://github.com/this-is-tobi/rta/commit/93c0927d82bf7149d6ec52f7628f13ce2cc2bf66))
* **agent:** titles and ids for the queue, the log and the sessions ([a7a5b1c](https://github.com/this-is-tobi/rta/commit/a7a5b1c573beae1a46027348091916016c44ee17))
* **builtin:** titles and ids for the lists people read ([d9f4323](https://github.com/this-is-tobi/rta/commit/d9f4323fa2283c308adb7af8200cef4d093c0b2c))
* **cli:** add --wide to draw every table whole ([6c9b5d1](https://github.com/this-is-tobi/rta/commit/6c9b5d19df1ccce81bd10fbf72119cecd8bc9c4c))
* **config:** add hooks.usage_keep, hooks.plans.copilot and hooks.prices ([53825d4](https://github.com/this-is-tobi/rta/commit/53825d49d93840388b0d082ec04ae73c65327b26))
* **grant:** revoke and renew from the detailed roster ([ab0ff15](https://github.com/this-is-tobi/rta/commit/ab0ff15ade3ece9c225683246b7b5b85a8decbdd))
* **hook:** install, status and doctor say where the status line goes ([c8c9263](https://github.com/this-is-tobi/rta/commit/c8c9263765f94e4923ed2e3f3e4d46907e03ec14))
* **hook:** rta as Claude Code's and Antigravity's status line ([b4b9067](https://github.com/this-is-tobi/rta/commit/b4b90679923e66a5158cf3b48758d5622e3a6c8f))
* **plans:** read Codex's plan windows from its history ([cc1f01d](https://github.com/this-is-tobi/rta/commit/cc1f01dd10c54e3bb51ba7cc17a3f64b0da4c1ed))
* **plans:** read the plan windows AI CLIs hand their status line ([b0735dc](https://github.com/this-is-tobi/rta/commit/b0735dcf31a9f730b42e250890f28536b240980f))
* **plugin:** let a key answer a section's rows and the plain list both ([fe052ce](https://github.com/this-is-tobi/rta/commit/fe052cea761c5fbfbe6ddddbf84bdfc245b8a21d))
* **render:** draw a table a row to a line, each value cut by its shape ([dc5a3e1](https://github.com/this-is-tobi/rta/commit/dc5a3e1e072b879279f4e27edb615313429d1534))
* **render:** draw tables borderless, laid out by one fit ([d8c1a18](https://github.com/this-is-tobi/rta/commit/d8c1a18febe26c95109d904dfc8545726be0d9b7))
* **tui:** find a row and its heading from the drawing's marks ([783b8f1](https://github.com/this-is-tobi/rta/commit/783b8f182f1175c184f3cff2169217c55b909747))
* **tui:** give every key hint a group for the keys overlay ([1e6eb45](https://github.com/this-is-tobi/rta/commit/1e6eb456d7292fb0a48cf5e2a9bff37dbf567c8f))
* **tui:** group the keys overlay, let it scroll and list the answer key ([36768e4](https://github.com/this-is-tobi/rta/commit/36768e4a1967eb68eb7d84c71b4199d3e633fcb1))
* **tui:** hold the cursor's row by its id and say when it left ([a5cb319](https://github.com/this-is-tobi/rta/commit/a5cb3195db5e36c544965972c0f700348a7b6e14))
* **tui:** put a cursor on every table ([9bee16e](https://github.com/this-is-tobi/rta/commit/9bee16e3ed32101b5f6ef9029e4236fe29487a33))
* **usage:** add the dated API price table with aliases and hooks.prices overrides ([0f97625](https://github.com/this-is-tobi/rta/commit/0f97625021fdfe611df44879296e379c8e511002))
* **usage:** catch up on the CLIs' history under a lock and a time budget, with Antigravity's totals ([38a80d9](https://github.com/this-is-tobi/rta/commit/38a80d9849209adbfbfa6967cc840d2dcd4961c1))
* **usage:** keep hourly token totals per file, with cursors that survive moves and rewrites ([a2918f0](https://github.com/this-is-tobi/rta/commit/a2918f0cf732cf343310b32e0846fd3eb2fc09bf))
* **usage:** read Claude Code's replies and limit refusals from its transcripts ([336a697](https://github.com/this-is-tobi/rta/commit/336a697cd2e243805c465b17c66d02086323d7c7))
* **usage:** read Codex's token counts from its rollouts ([358164c](https://github.com/this-is-tobi/rta/commit/358164cc9a528b39275a6cb17055aa8eaa3948c8))
* **usage:** read Copilot CLI's calls, credits and premium requests from its session events ([6b12046](https://github.com/this-is-tobi/rta/commit/6b120465ce46635fd298af529762960287cb8be4))
* **view:** a column's role ([b80327e](https://github.com/this-is-tobi/rta/commit/b80327ea71c6bdcbaf0ecf463182170dd16f6e91))
* **view:** add a heat chart, a grid of cells shaded by how large each is ([f5b1de2](https://github.com/this-is-tobi/rta/commit/f5b1de2c4cdd8cd33c898309424f93f46d783fe8))
* **view:** let a column ask to be read whole ([0cc1bf4](https://github.com/this-is-tobi/rta/commit/0cc1bf4c3ae8d545f03d4cde3821762d1902ab26))
* **view:** name a line chart's points so it has an axis along the bottom ([f2a4923](https://github.com/this-is-tobi/rta/commit/f2a4923c9c2aced24fc541946585f3be0099235c))
* wrap a table's values with W in the TUI and --no-trunc on the CLI ([470344f](https://github.com/this-is-tobi/rta/commit/470344f0a454c06969e2d8087e43400798f44dff))


### Bug Fixes

* **agent:** grade the refusals and reveals in the log's result column ([82fe03d](https://github.com/this-is-tobi/rta/commit/82fe03d7a0711682e7f817fa361723bc761b0975))
* **agent:** say in the queue which calls reveal a stored value ([c2a39c3](https://github.com/this-is-tobi/rta/commit/c2a39c386a1f4607b9cd4b48ecdfee81361878c9))
* **render:** draw a line chart to its pane, a line per series, over a legend ([366dc4f](https://github.com/this-is-tobi/rta/commit/366dc4f70eb06c5fe0c985236c4ef6b56414e131))
* **render:** grow only the widest prose column to fill a pane ([d4d017c](https://github.com/this-is-tobi/rta/commit/d4d017c466729da87804998803c60a6b9479db76))
* **render:** leave a column empty in every row off a screen and name it ([4160ff3](https://github.com/this-is-tobi/rta/commit/4160ff3b83a8572a6be5421355ed787d0d2a13ea))
* **render:** write a chart's unit in markdown where it is read ([e2dfe9c](https://github.com/this-is-tobi/rta/commit/e2dfe9c04ad55d098a3666cfcc84a2a7ddf513f7))
* **sys:** read a Mac's disk from its Data volume, not the sealed system root ([97d5fe9](https://github.com/this-is-tobi/rta/commit/97d5fe90357655abf1703505d2f8309153d4ae88))
* **tui:** keep a table's headings and the selected record's name on the pane ([294ef25](https://github.com/this-is-tobi/rta/commit/294ef2587e2d6ff8a8ae322068146fcdab2b76b5))
* **tui:** keep each fact of a tile on one line ([160a7ae](https://github.com/this-is-tobi/rta/commit/160a7ae1af00c26ff2e32e32bd8e32d2975b2be5))
* **tui:** open a detailed page with the verdict its tile showed ([d1f1230](https://github.com/this-is-tobi/rta/commit/d1f1230e8e7ca2a343983293de33680f0e12ff5d))
* **tui:** run a kv read at once when its store opens with nothing typed ([8c1e027](https://github.com/this-is-tobi/rta/commit/8c1e027d6b8788c241387c21a812cb123bf38e7a))


### Performance Improvements

* **plans:** read Codex's recent days, and the end of a rollout in growing chunks ([69ea8bd](https://github.com/this-is-tobi/rta/commit/69ea8bd661cf634e1338e54f59f0f54af4fab87a))


### Code Refactoring

* **audit:** move the JSONC stripper to internal/jsonc ([4fc57a7](https://github.com/this-is-tobi/rta/commit/4fc57a78921d22d64a6134e78ff6417b35e9ad0d))
* **render:** cut a value by its shape, shared by tiles ([b036151](https://github.com/this-is-tobi/rta/commit/b0361517885601a1fff4f73199d9c32a5cdad53b))

## [0.71.0](https://github.com/this-is-tobi/rta/compare/v0.70.0...v0.71.0) (2026-12-21)


### Features

* **agent:** a session's page and timeline say which rule told before a call ([3ec5011](https://github.com/this-is-tobi/rta/commit/3ec5011b5154673b06dcdf4565f392bd381ddd64))
* **agent:** a session's timeline and page show each ask and how it ended ([ab89abb](https://github.com/this-is-tobi/rta/commit/ab89abb903199d35c303206d792068ada6a02a0e))
* **agent:** the overview says what the rules told you of today ([56c7993](https://github.com/this-is-tobi/rta/commit/56c7993da384b12b333de3a53d502576a2eee0d7))
* **audit:** grade a project's .codex/config.toml ([2f9ceff](https://github.com/this-is-tobi/rta/commit/2f9cefff97f44aca34abcf5067a8247c94f3aaf9))
* **audit:** read Antigravity's MCP files and the serverUrl of its servers ([507e0db](https://github.com/this-is-tobi/rta/commit/507e0db02149b5c3b2f98428482a4ade21ee62ad))
* **config:** hooks.rules holds four rules that tell besides the rule of two ([a6f3aeb](https://github.com/this-is-tobi/rta/commit/a6f3aeba4b67b99066b25999a49abaf4e304c92e))
* **config:** hooks.rules.rule_of_two says whether a cli asks before the rule of two ([e4dbc73](https://github.com/this-is-tobi/rta/commit/e4dbc733c0f33741b99bf026c442d90905a63581))
* **hook:** a session's state: what it touched since the person last let a send through ([5d63daf](https://github.com/this-is-tobi/rta/commit/5d63daffd88bef2b4cc6a08c93bddc7556b6e3b8))
* **hook:** ask before a send that would complete the rule of two ([9d9c547](https://github.com/this-is-tobi/rta/commit/9d9c54762bd9f8acdac8523bc3325c1cbe5f2d8e))
* **hook:** note to the agent the rta tools for a program it runs, where rta offers them ([5294531](https://github.com/this-is-tobi/rta/commit/52945317a200e6014ee6bbb310f835edaea29a0c))
* **hook:** rta hook rules lists, sets and tries every rule ([2cf11b0](https://github.com/this-is-tobi/rta/commit/2cf11b0cde2f784fbb608b3b8fb4724f0a7909d2))
* **hook:** rta hook rules lists, sets and tries the rule of two ([ae7d11d](https://github.com/this-is-tobi/rta/commit/ae7d11d6a482f8aec2cbe3593b6def3caa840f91))
* **hook:** rta_commands tells of every command that decides what agents may do ([bcdec8f](https://github.com/this-is-tobi/rta/commit/bcdec8f1751a5144f1b7591b7e12aff681b04199))
* **hook:** tell before a command that destroys what it cannot give back ([5f0bc0e](https://github.com/this-is-tobi/rta/commit/5f0bc0ee70011b24951abacbeba8ee7e465b8fe9))
* **hook:** tell when a call touches a secret, or runs a command that is the person's ([f49a8f3](https://github.com/this-is-tobi/rta/commit/f49a8f37ee5432fc9ceeda76d0ff36f1393460b0))
* **hook:** with a rule on, the hooks wait for rta's answer before a call ([9a91400](https://github.com/this-is-tobi/rta/commit/9a914008a97f4cff5210e68847b1965a157d3fc8))
* **mcp:** register rta with Antigravity through agy mcp add ([f4f6504](https://github.com/this-is-tobi/rta/commit/f4f65044687f292ec590ab11a6dc3bd91b0b5dfa))


### Bug Fixes

* **audit:** read claude code and codex where their own variables keep them ([7467ff5](https://github.com/this-is-tobi/rta/commit/7467ff59034e09d2bdd84d042bf9891b8d91c3d3))
* **hook:** openssl s_client sends and reads like the other socket programs ([86d1194](https://github.com/this-is-tobi/rta/commit/86d1194b4067e36bdbc61c6a4bf1b0b40796bbdb))
* **hook:** read a trusted Codex project's servers for the nudge ([ff83bf8](https://github.com/this-is-tobi/rta/commit/ff83bf8573043d5936d91c6e723346db77be3aeb))
* **hook:** tell of an rta command with a flag's value before its words ([4d81395](https://github.com/this-is-tobi/rta/commit/4d813959472efb762585a4f46303df93db92045d))


### Code Refactoring

* **activity:** a call keeps every rule's answer, not only the last ([a51376a](https://github.com/this-is-tobi/rta/commit/a51376a06126ec17463600570cbfca01bba2a4af))
* **audit:** claude code's registrations are read beside every other client's ([3b205ae](https://github.com/this-is-tobi/rta/commit/3b205ae62dbeda425e501d9c9dd00b0ebe2829e1))
* **cert:** guard an empty chain in a way gosec's slice bounds check can follow ([246504c](https://github.com/this-is-tobi/rta/commit/246504c72d591289789f00f948b93c6408bb1ff2))
* **hook:** an answer before a call carries every rule's words, each to whom it is for ([f927b50](https://github.com/this-is-tobi/rta/commit/f927b5053070f03f77c4ff2914ff36546d42b514))
* **hook:** one judgement of a call, for the views and the hooks alike ([0abdc70](https://github.com/this-is-tobi/rta/commit/0abdc70f4e12ed59a0e7baf466a14c76225d1433))
* **hook:** one test for a call to rta's own server, by the name its cli gives it ([bef2270](https://github.com/this-is-tobi/rta/commit/bef2270d11d207245f634be36c3ff3a859ce23b3))

## [0.70.0](https://github.com/this-is-tobi/rta/compare/v0.69.0...v0.70.0) (2026-12-20)


### Features

* **activity:** a local record of what the ai clis report, by day, with retention ([23e1538](https://github.com/this-is-tobi/rta/commit/23e1538baf6f3324cd8b531836a583e01f5cf1cf))
* **agent:** a narrow session list keeps the column that warns of a session in it ([c36d105](https://github.com/this-is-tobi/rta/commit/c36d1055c9d309bc0a7fd1cf9a482fb807eba6e6))
* **agent:** a session's page shows its calls to rta as rta's sealed record has them ([28d3539](https://github.com/this-is-tobi/rta/commit/28d35395e35372028b20b2b8c5c17967aa2ff3d7))
* **agentlog:** read the calls of a window of the record, without their arguments ([d25df75](https://github.com/this-is-tobi/rta/commit/d25df75ff60d016b2e83c88d1919900c8913e1cf))
* **agent:** the overview names a session that reached outward after untrusted input and a secret ([de2d619](https://github.com/this-is-tobi/rta/commit/de2d619358882a6fba2c6d325d83344b8782cd39))
* **agent:** the session list and page say what each session touched, and in what order ([47b7124](https://github.com/this-is-tobi/rta/commit/47b71245c78e0ed9259d26a0fd16b16dc31c8878))
* **agent:** the session list names a cli by a short name where it has one ([41910b8](https://github.com/this-is-tobi/rta/commit/41910b8547f1cdf6a121badf677fa9dfeec11033))
* **agent:** the sessions your ai clis ran, one session's timeline, and the overview's rows ([8b0836a](https://github.com/this-is-tobi/rta/commit/8b0836a9960ad9dcee9f1b8d301c89a91d448ec9))
* **config:** hooks.keep and hooks.max_mb say how much of the cli record is kept ([76c5397](https://github.com/this-is-tobi/rta/commit/76c5397a82f3f5b8b0237dc0877418dddab229e7))
* **hook:** hear antigravity: its prompt once a turn, its subagents under their root ([0454b9d](https://github.com/this-is-tobi/rta/commit/0454b9d114e769a93efb016a3cf35162be56d57c))
* **hook:** hear codex: a call that only ended, and the files a patch names ([f5dfde8](https://github.com/this-is-tobi/rta/commit/f5dfde8edeef0d3bda1d8b5303bcb2ff25beef56))
* **hook:** install into codex and antigravity; a hooks file of yours is read, never written ([13794d1](https://github.com/this-is-tobi/rta/commit/13794d1c6a353809026942b72ab35e9a979296d5))
* **hook:** nested and alternative payload keys, a failure field, subagents under their root ([ca555e2](https://github.com/this-is-tobi/rta/commit/ca555e259f5f1416833961e5f311e72ff154f390))
* **hook:** rta hook install, uninstall and status, writing only files rta owns ([dada65f](https://github.com/this-is-tobi/rta/commit/dada65fa2e4abea8a28404162f236887286d8c65))
* **hook:** say when an AI CLI ran and its hooks did not report it ([916bad4](https://github.com/this-is-tobi/rta/commit/916bad45c06791277ebd427ea8508c589c81ed8e))
* **hook:** tell what a recorded call touched: untrusted input, a secret, a reach outward ([993e32f](https://github.com/this-is-tobi/rta/commit/993e32fb42af2b96f11bc23696dab5580d22a85a))
* **hook:** the claude code and copilot cli entries, and what each event becomes ([3ce98fe](https://github.com/this-is-tobi/rta/commit/3ce98fe6ebce99577db454854a44d02de28f9cfb))
* **hook:** the receiver the clis run, dispatched before the registry and plugins ([97faf99](https://github.com/this-is-tobi/rta/commit/97faf999f08a3f8bbde75111f66b72e152975cbf))
* **textclean:** mask the secrets a command line or a sentence carries ([1f5c9f1](https://github.com/this-is-tobi/rta/commit/1f5c9f15ed2f680cbd02a40050126235a1b1e230))


### Bug Fixes

* **agent:** a session list's did ends in an ellipsis when it leaves a kind out ([d132050](https://github.com/this-is-tobi/rta/commit/d132050494e515f31b69eda26153a0c49840ad68))
* **theme:** a call the person stopped is drawn muted, not plain beside ok and failed ([07de058](https://github.com/this-is-tobi/rta/commit/07de0586885ddb6a7194ebfefc05d35ca8fba936))
* **theme:** an edited hook and one that records elsewhere are drawn amber, as outdated is ([dd341b8](https://github.com/this-is-tobi/rta/commit/dd341b8f29a6f1c2b720a98db2dac91c7247a206))
* **yamlguard:** a document that crashes the yaml decoder is a refused file, not a crash ([c861467](https://github.com/this-is-tobi/rta/commit/c861467650e0e4985976e4f7c20f94881969661e))


### Code Refactoring

* **hook:** one reading of each cli's hooks, shared by status, the doctor and the tile ([81b616e](https://github.com/this-is-tobi/rta/commit/81b616e48b636b2ccc31b8cd64840c8889203467))


### Dependencies

* **deps:** update go modules ([af99cb3](https://github.com/this-is-tobi/rta/commit/af99cb33b69a506018aebf3bad4866d3d3578211))
* **make:** fuzzing spends its time fuzzing, not minimizing each new input ([fe18d85](https://github.com/this-is-tobi/rta/commit/fe18d85e4c0920503bede064948c3476c3c6c222))

## [0.69.0](https://github.com/this-is-tobi/rta/compare/v0.68.0...v0.69.0) (2026-12-19)


### Features

* **plugin:** a bare action may carry a required flag that Seed reads ([0802be6](https://github.com/this-is-tobi/rta/commit/0802be672f223a97a05f56a3f59e24b186e5b571))
* **plugin:** a drawing's reply warns when a name is spelled as another's ([eb39046](https://github.com/this-is-tobi/rta/commit/eb390463309e4891fe7181b07ee89539dfcde5c6))
* **render:** a usage cell on a screen draws a bar beside its number ([ebabd81](https://github.com/this-is-tobi/rta/commit/ebabd81868efaea4c525f82a1b0835ee47161982))
* **sdk:** sdktest.Preview runs a NoPreview capability a test points at a fake ([5eb538e](https://github.com/this-is-tobi/rta/commit/5eb538ecdfe8f82b97261fe68e0ec07f74917c52))
* **tui:** a key/value tile draws the trend of each figure its lines name ([7c58c03](https://github.com/this-is-tobi/rta/commit/7c58c0342a6ee174f904fac87e6592f68d58bae5))
* **tui:** a write whose answer carries a warning opens it as a page ([578df0f](https://github.com/this-is-tobi/rta/commit/578df0fc31789377a0b839e81d3b8bd7e411a314))
* **view:** a key/value line names the number it is the sentence of ([2f90cd5](https://github.com/this-is-tobi/rta/commit/2f90cd59743c658b0f8cfb3a2af47c209e912d7c))
* **view:** every kind of answer carries warnings ([7bf2df3](https://github.com/this-is-tobi/rta/commit/7bf2df3ad6980d1ce4d7aa46894d0a50e753ca74))


### Bug Fixes

* **plugin:** an action's seeds are listed and checked in one order ([6a9a067](https://github.com/this-is-tobi/rta/commit/6a9a0679a1d19faf2ce52a509e962b7ca32ab286))
* **sys:** the overview's load number is the five-minute share its line prints ([53c4367](https://github.com/this-is-tobi/rta/commit/53c4367426d45c101d9d5a7eadc77849c79dcf05))

## [0.68.0](https://github.com/this-is-tobi/rta/compare/v0.67.0...v0.68.0) (2026-12-19)


### Features

* **sdk:** a refusal on a name's drawing hands over the call on the name ([12700fd](https://github.com/this-is-tobi/rta/commit/12700fd7161c3af269677ab5e7b47bc8c69500e7))
* **view:** a walk that maps every string of a view but each table's cursor ([1e331ac](https://github.com/this-is-tobi/rta/commit/1e331ac26e415ecfe7d8690dfcd96d2e2bfdb15d))


### Bug Fixes

* **mcp:** a cursor reaches the agent exact, its unseen characters escaped ([0247852](https://github.com/this-is-tobi/rta/commit/0247852e0ffbb7b10ebb0e00e66965dedf7ef361))


### Code Refactoring

* **kv:** a key's drawing is answered through plugin.Drawing ([620cbdf](https://github.com/this-is-tobi/rta/commit/620cbdfaeda47798b8d5d58aa2f3800628bfe367))

## [0.67.0](https://github.com/this-is-tobi/rta/compare/v0.66.0...v0.67.0) (2026-12-19)


### Features

* **mcp:** the handshake says a quoted name is a JSON string ([f8918df](https://github.com/this-is-tobi/rta/commit/f8918dfc19bbe179902fba46d003754e85092b63))


### Bug Fixes

* a name drawn quoted is the JSON string of the name ([863fad1](https://github.com/this-is-tobi/rta/commit/863fad10cce72cca2ce2fd35174013d180fce285))
* **grant:** a refusal says when a record is spelled as a list draws a name ([07f861c](https://github.com/this-is-tobi/rta/commit/07f861cc718410cf86b461275631a35fe1c14ffa))
* **kv:** a key never opens with a quotation mark, and its drawing gets the call on it ([525354e](https://github.com/this-is-tobi/rta/commit/525354e78683c2f8f997cca666cb18908a134aaf))

## [0.66.0](https://github.com/this-is-tobi/rta/compare/v0.65.1...v0.66.0) (2026-12-18)


### Features

* **sdk:** a column of names hands each name over as it is ([e8d8880](https://github.com/this-is-tobi/rta/commit/e8d8880a238c52bdb6a503fb21309ed9176c81c3))


### Bug Fixes

* **mcp:** the session cap closes the session opened first and loses none in a burst ([45bd0ef](https://github.com/this-is-tobi/rta/commit/45bd0ef52696e427481b01c26240b7cd22eba661))
* rta's own lists of names hand each name over as it is ([00d9157](https://github.com/this-is-tobi/rta/commit/00d9157d538642098b2c355d7e49f5c372453e6f))
* **tui:** a row's key is the name its list sent, never its drawing ([1806710](https://github.com/this-is-tobi/rta/commit/1806710e1d5d7d430ab6eeaf9edfbc129a95b14b))

## [0.65.1](https://github.com/this-is-tobi/rta/compare/v0.65.0...v0.65.1) (2026-12-18)


### Bug Fixes

* **cli:** -o md closes the code block a text leaves open ([a8777d8](https://github.com/this-is-tobi/rta/commit/a8777d82d9456378dd14d84b6a18ed17365cf7ef))
* **cli:** a fenced block opens and closes where CommonMark says it does ([649d249](https://github.com/this-is-tobi/rta/commit/649d24919179dd5832a99c66686199014b883158))
* **tui:** a row's key acts on the server its list was read from ([1cd987c](https://github.com/this-is-tobi/rta/commit/1cd987c3dab60fa6b55c8dc8c5a140d4ceff6929))

## [0.65.0](https://github.com/this-is-tobi/rta/compare/v0.64.1...v0.65.0) (2026-12-18)


### Features

* **mcp:** read the remotes of the checkout rta was started in ([9cd73ce](https://github.com/this-is-tobi/rta/commit/9cd73cec7d6d499f48277729229371669a1c335f))
* **plugin:** a row action names the section of a page whose rows it reads ([bd19a40](https://github.com/this-is-tobi/rta/commit/bd19a40ed98418ce8b8407ce5b8ae8deebd7c1e4))
* **sdk:** an input can be filled from the git checkout rta works in ([44886b4](https://github.com/this-is-tobi/rta/commit/44886b4050e1c0c5e255bddf668b8ae971020c82))
* **sdktest:** an action naming a section is held to the table that section holds ([ddabdec](https://github.com/this-is-tobi/rta/commit/ddabdecf1277966fb63607d660575ff663c24f6c))
* **tui:** a page of several lists is walked from one list to the next ([655e5fd](https://github.com/this-is-tobi/rta/commit/655e5fd5615e67589e37381641bf5cc5bc295e83))
* **tui:** a refresh or a sort keeps the cursor on its row in its own list ([e2453b4](https://github.com/this-is-tobi/rta/commit/e2453b41517eb0c03b6d6dac791edc36a30e7d83))
* **tui:** the keys a row answers are its own list's actions ([18dad2c](https://github.com/this-is-tobi/rta/commit/18dad2c36d4bf9fda6fbc65ab14ff04cd6761f61))
* **tui:** the tables a cursor walks on a page are the ones its actions name ([5b20d64](https://github.com/this-is-tobi/rta/commit/5b20d649406744d7d6d066273def732205d22c71))


### Bug Fixes

* **tui:** a list drawn as records keeps the cursor's record in view ([d285ef4](https://github.com/this-is-tobi/rta/commit/d285ef475551aed61bc1beeec4608e4f494874b8))
* **tui:** a row whose identity cannot be read says so instead of doing nothing ([2494e95](https://github.com/this-is-tobi/rta/commit/2494e9587c204469b9f09e7d44c19a2214a605f5))
* **tui:** a sort names its list and column as the pane draws them ([a509dfb](https://github.com/this-is-tobi/rta/commit/a509dfbb02253f7f545637ff8604cab5950c6e17))


### Code Refactoring

* **cli:** the row highlight names the section whose table it marks ([185e7a4](https://github.com/this-is-tobi/rta/commit/185e7a4012883205473f6d87aa70c2124a3e808f))

## [0.64.1](https://github.com/this-is-tobi/rta/compare/v0.64.0...v0.64.1) (2026-12-15)


### Bug Fixes

* **plugin:** rta knows all nineteen first-party plugins, and its docs name every one ([34b0a78](https://github.com/this-is-tobi/rta/commit/34b0a7836d7251ca12c18b63e22993f2ca8a29de))

## [0.64.0](https://github.com/this-is-tobi/rta/compare/v0.63.0...v0.64.0) (2026-12-15)


### Features

* **codec:** convert data between json, yaml, ndjson, csv and tsv, keeping key order ([22078bd](https://github.com/this-is-tobi/rta/commit/22078bd820df5fb32e62a86c5ce1072a1b3db14e))
* **plugin:** a plugin declares the programs it runs, and every surface that warns names them ([0ab8e04](https://github.com/this-is-tobi/rta/commit/0ab8e04cbdd02c64dc81c249f57a31b227110f7c))


### Bug Fixes

* **cli:** a markdown table is drawn as its rows, not joined into one paragraph ([7cbc2ac](https://github.com/this-is-tobi/rta/commit/7cbc2ac52b144ad25aa428677fc7c49001e0fabb))

## [0.63.0](https://github.com/this-is-tobi/rta/compare/v0.62.4...v0.63.0) (2026-12-15)


### Features

* **plugins:** configure the kubeconfig files plugins read ([faa9f65](https://github.com/this-is-tobi/rta/commit/faa9f65124902084811cc5c03a0089da59364d66))


### Dependencies

* **deps:** update github.com/charmbracelet/x/exp/teatest/v2 to ca85e24 ([7095404](https://github.com/this-is-tobi/rta/commit/7095404bbccf344515cb6321cd09e007fec70735))

## [0.62.4](https://github.com/this-is-tobi/rta/compare/v0.62.3...v0.62.4) (2026-12-11)


### Dependencies

* **deps:** update filippo.io/age to v1.4.0 ([43a3451](https://github.com/this-is-tobi/rta/commit/43a3451024027f054823504f087167b3081ea601))
* **deps:** update go modules ([71ecbc4](https://github.com/this-is-tobi/rta/commit/71ecbc40a31471ce3693edcfbca36a7964de2e05))
* **deps:** update go toolchain to v1.27.5 ([7ab06b0](https://github.com/this-is-tobi/rta/commit/7ab06b08ea4f3cac0c8fa3f8abaaa04c4f74bb23))
* **deps:** update golang.org/x/net to v0.64.0 ([291eae6](https://github.com/this-is-tobi/rta/commit/291eae6c5c8c13d069933748e04f2be469e2a2bb))

## [0.62.3](https://github.com/this-is-tobi/rta/compare/v0.62.2...v0.62.3) (2026-12-01)


### Dependencies

* **deps:** update go modules ([f098a6c](https://github.com/this-is-tobi/rta/commit/f098a6caa58950631e347b0e00586e621c2b5857))

## [0.62.2](https://github.com/this-is-tobi/rta/compare/v0.62.1...v0.62.2) (2026-11-28)


### Bug Fixes

* **tui:** bubbles 2.2.2 ends the panic on a word-forward delete, so the keys reach every box ([2932973](https://github.com/this-is-tobi/rta/commit/2932973bad26ac5b08b22a1302f07b574a840932))


### Dependencies

* **deps:** update gcr.io/distroless/static-debian13 to 8ce6dd8 ([5f82a71](https://github.com/this-is-tobi/rta/commit/5f82a71c3e8f64ce279c4fc1510f7f6a17c3bdb3))
* **deps:** update go modules ([efd6c6f](https://github.com/this-is-tobi/rta/commit/efd6c6f331beb9822e0f673518bf8777549d3c97))

## [0.62.1](https://github.com/this-is-tobi/rta/compare/v0.62.0...v0.62.1) (2026-11-16)


### Dependencies

* **deps:** update gcr.io/distroless/static-debian13 to aafe993 ([80f2bcc](https://github.com/this-is-tobi/rta/commit/80f2bcc32dc4038977999ecf2542debbcf7a9357))
* **deps:** update go modules ([98c9eb3](https://github.com/this-is-tobi/rta/commit/98c9eb35771e8e61b632285ff503b61ebd53d1f7))

## [0.62.0](https://github.com/this-is-tobi/rta/compare/v0.61.0...v0.62.0) (2026-11-13)


### Features

* **cli:** explain and completion name a CA setting a secret can fill ([ffe3752](https://github.com/this-is-tobi/rta/commit/ffe37529b63a4996312cf1de0e1d03fec2cf6454))
* **profile:** a CA setting is read from a secret for each call ([444a8be](https://github.com/this-is-tobi/rta/commit/444a8be85a99eb2153e310542e13583f06eb6cce))
* **sdk:** a certificate read for a call reaches the handler as a file ([24f875a](https://github.com/this-is-tobi/rta/commit/24f875a99a243ce145fb60f7eaed9961c7b4d990))
* **sdk:** a setting can declare that the file it names holds certificates ([245c132](https://github.com/this-is-tobi/rta/commit/245c132854a34dfc1c5da97f02f4c3a64f9c33cc))


### Bug Fixes

* **plugin:** an unpinned section for a dev build no longer calls it installed ([768fb61](https://github.com/this-is-tobi/rta/commit/768fb61cf6c61e2ad4ffcdeabb8b6970c8d4c9da))
* **sdk:** a CA read for each call that went stale is not called a copy ([fcf63b1](https://github.com/this-is-tobi/rta/commit/fcf63b1f7ae4c068f796ca1e7296f0f1719b5c72))
* **sdk:** a copy of a CA that went stale is named by its date ([9c08063](https://github.com/this-is-tobi/rta/commit/9c0806361a1eed12268dd6e6bcc28c614f68cf4c))
* **sdk:** a private key a profile gives a setting is refused unread ([485474b](https://github.com/this-is-tobi/rta/commit/485474bad325a5766055775d36c6ccbb4b07ae5b))
* **tui:** a tile's refusal names where its settings are stated ([5263d4c](https://github.com/this-is-tobi/rta/commit/5263d4c0135ad618abc9be8195c948519db7f17f))


### Code Refactoring

* **format:** one join for a list a sentence reads with and ([93b4425](https://github.com/this-is-tobi/rta/commit/93b4425e6b7ea4f656ed9195f3fb65f8d28733f3))

## [0.61.0](https://github.com/this-is-tobi/rta/compare/v0.60.0...v0.61.0) (2026-11-13)


### ⚠ BREAKING CHANGES

* **sdk:** view.Error holds the chain a server presented, so two errors no longer compare with ==; compare the fields a check needs.

### Features

* a server nothing vouches for is trusted on first use, through a forward or on your word ([6b32804](https://github.com/this-is-tobi/rta/commit/6b32804767f308d231217aa0acf27c36fa4c1f03))
* **sdk:** a plugin reports the certificate a server presented, and is handed the ones trusted ([3abd850](https://github.com/this-is-tobi/rta/commit/3abd8501b770ca4d45b9f1db037f3a57f7b4e02c))


### Bug Fixes

* **config:** the hint for a key nothing reads names every spelling of it, not three ([1b41330](https://github.com/this-is-tobi/rta/commit/1b4133020e94ad9210bf9237c788d5f4d96018e4))
* **plugin:** the README card and a dev run say a dev build reads no plugins: section ([236c8e8](https://github.com/this-is-tobi/rta/commit/236c8e824cc08821c65e1457b14af428e73f09c8))

## [0.60.0](https://github.com/this-is-tobi/rta/compare/v0.59.0...v0.60.0) (2026-11-12)


### ⚠ BREAKING CHANGES

* a ttl outside its bounds, or written with a sign, is refused before the call runs, and an agent's ttl must match the schema's duration pattern.
* `rta dashboard add --set` is --with, and its core.dashboard.set.* refusals are core.dashboard.with.*.
* **sdk:** a plugin built on this SDK whose plain key means different things to two capabilities, or whose dotted key is not the capability's own, exits at start with the rule it broke, and sdktest fails it.
* **config:** plugins.cert.warn-days, plugins.eol.warn-days and plugins.audit.warn-days are warn-within, written with a unit (30d); plugins.eol.catalogue.limit is products.limit; plugins.eol.products is watch.products; plugins.net.dns.server is dns.resolver. --warn-days is --warn-within, net dns --server is --resolver, and an agent calling net.resolver.set names nameserver.
* **policy:** a policy file states max-ttl, never-profile, require-scope and require-repo-policy. One stating maxTTL, neverProfile, requireScope or requireRepoPolicy refuses every gated call until the key is respelled, so a team sharing .rta-policy.yaml upgrades rta together.
* **config:** a profile connection states `tunnel-tls: true`; a connection stating `tunnelTLS` is refused until it is renamed, and `tunnel-tls` on a connection whose plugin takes no URL is refused.
* **sdk:** a plugin whose TLS switch offers `insecure` as its only word for off no longer registers; offer `disable`, `off`, `false` or `none`.
* **net:** `rta net send --tls` to a host whose certificate this machine does not trust, or that is not valid for the name the call uses, is refused. Name its CA with --ca-file (a self-signed host's own certificate) or the name with --tls-server-name.
* **config:** a plugins: section stating a key no capability of the plugin reads stops that plugin's calls (core.config.unapplied) until the key is fixed or removed; `rta config check` and `rta doctor` name it with its line. A dashboard tile whose with: names an input its capability does not take draws an error instead of running. `rta config set` and the TUI write a dotted key as one key.
* **plugin:** `rta plugin upgrade <name>` against an index that claims an older version exits 3 without --yes where nobody can be asked, and `rta plugin upgrade --all` exits 1 when it holds one back. The Available cell of `rta plugin outdated` carries "(older)" beside such a claim.
* **agent:** in `rta agent log` output read by a script, profile is "—" rather than "" when the call named no connection, revealed is "no" rather than "-", and seq in -o json and yaml records is a number rather than a string.

### Features

* a grant's, an approval's and a lock's ttl is a length of time the host checks ([d258f4b](https://github.com/this-is-tobi/rta/commit/d258f4b6c5a9a6aec64454ff13d59501e3cdb115))
* a tile takes its inputs with --with, and --consent-wait reads rta's grammar ([281b64d](https://github.com/this-is-tobi/rta/commit/281b64dc51d91f9e5ddebbaba752ca2aa4e6e1aa))
* **config:** a plugin key is one key flat or nested, and a key nothing reads stops the plugin ([36ec337](https://github.com/this-is-tobi/rta/commit/36ec337d811c083961227de3cd0914f584ca83f4))
* **config:** built-in keys say what they hold, and warn-within takes a length of time ([131e9d1](https://github.com/this-is-tobi/rta/commit/131e9d1d8d9e9db5c0415a41347498e4934f6e42))
* **config:** tunnel-tls is spelled like every other key, and refused where it fills nothing ([3a30627](https://github.com/this-is-tobi/rta/commit/3a30627f3f4c0ea071e11ee3f9a3ac482de6c5b7))
* **plugin:** a move between builds and a repin name the keys the build does not read ([9aecb66](https://github.com/this-is-tobi/rta/commit/9aecb66a05b9d5b44ecea07b5ccfd7d4a84db596))
* **plugin:** a move onto a build that ran here before says what applies again ([d4c3dcf](https://github.com/this-is-tobi/rta/commit/d4c3dcf3eb25b075cd18bdea1d32c8bfb33f4b21))
* **plugin:** an upgrade asks before it moves a plugin back, and a sweep holds it ([06832fd](https://github.com/this-is-tobi/rta/commit/06832fd818a54b9c2fd6483e405577b5d9ce9e84))
* **policy:** a policy key is spelled like every other key ([e0e24db](https://github.com/this-is-tobi/rta/commit/e0e24dbcb3f7070a84de12bf76f754c5ed3ef802))
* **profile:** rta profile set writes a connection's secrets-from ([764e5f7](https://github.com/this-is-tobi/rta/commit/764e5f7b519efcf053cfe536d522c68ed6fea6a3))
* **sdk:** a CA file setting completes like a path, and no plugin turns tls off with insecure ([8c7d332](https://github.com/this-is-tobi/rta/commit/8c7d332a5da1ad041d10b6ad87eb33b487f03bba))
* **sdk:** a config key means one thing to every capability that reads it ([3187abd](https://github.com/this-is-tobi/rta/commit/3187abd8eb9473da951ea168985fbaee01a034e1))
* **sdk:** a plugin names the config keys it renamed ([5aa9b66](https://github.com/this-is-tobi/rta/commit/5aa9b661e20a8c8643154b1f63c8469b4a212adc))
* **sdk:** a plugin's client follows a redirect only within its address, and says why it stopped ([5abd3cc](https://github.com/this-is-tobi/rta/commit/5abd3cc576ab685608c59027ca0fa6f48d490364))
* **sdk:** plugin.Service declares a connection once and reads its target, TLS and failures ([5608252](https://github.com/this-is-tobi/rta/commit/560825235eb2c668b43959e1106abbd7c036343a))


### Bug Fixes

* **agent:** a shipped record spells nothing one way, and its seq is a number ([fad6424](https://github.com/this-is-tobi/rta/commit/fad642467878b2795d6067e55e1c568118341d49))
* **agent:** refused calls are said refused, not pending ([23c129b](https://github.com/this-is-tobi/rta/commit/23c129bca76afa4f9c8c2b5fce5fa3471964c79a))
* **agent:** the record masks every credential the http dry run masks ([d137754](https://github.com/this-is-tobi/rta/commit/d137754a60f280ce246136b395f89283402791ce))
* **audit:** ~ stands for the home directory only on a path under it ([30d895c](https://github.com/this-is-tobi/rta/commit/30d895cf067ff3f4c855d730b7e99b99e7133888))
* **audit:** a gateway URL that url.Parse refuses still has its credential hidden ([a87fb12](https://github.com/this-is-tobi/rta/commit/a87fb12eff395119987d0a767d0da9712ea94c5b))
* **audit:** audit.web goes through the proxy the environment names ([c4d7f12](https://github.com/this-is-tobi/rta/commit/c4d7f1299157e115dc788099317b364c38a59fbe))
* **cli:** any value of NO_COLOR turns the colour off, as no-color.org says ([252b102](https://github.com/this-is-tobi/rta/commit/252b102bd90f5b2fe07c0e2eafe3af9c48a3639e))
* **config:** a confine that is not strict stops plugins instead of freeing them ([f071b53](https://github.com/this-is-tobi/rta/commit/f071b53ec5e751455be3657f55386b31916d5b75))
* **config:** a pin too short to trust is called short, not stale ([2fcc0c4](https://github.com/this-is-tobi/rta/commit/2fcc0c4e1dfd14781c9c778ab794c5f9e74d8b8e))
* **config:** a value YAML would misread is written so the file still loads ([1a3a96d](https://github.com/this-is-tobi/rta/commit/1a3a96d4ee4112bd7b10d96f948da5113a2f5e21))
* **config:** rta config edit saves the fix to a file that does not parse ([a31649a](https://github.com/this-is-tobi/rta/commit/a31649a5d57175cd31c8b1c7687b3bc1a7c8b2df))
* **config:** the schema of a plugin with a key inside another's name is written ([5e39df1](https://github.com/this-is-tobi/rta/commit/5e39df14d2daa8649f2383aef7e959c7759919dd))
* **explain:** a config key is spelled as `rta config set` takes it ([f7f9872](https://github.com/this-is-tobi/rta/commit/f7f9872feab55c9b10fcea9e95a44e4166903354))
* **git:** a token in an https URL is masked whatever case its scheme is written in ([2322415](https://github.com/this-is-tobi/rta/commit/232241583e416b0f639c6855a3d0905cc6e70316))
* **grant:** a grant naming no agent is a question when the record has seen another ([e86390e](https://github.com/this-is-tobi/rta/commit/e86390e5ee26ccbaeed379844e3c8c9872f3269d))
* **grant:** a grant on a whole plugin is asked about on a server too ([570863f](https://github.com/this-is-tobi/rta/commit/570863f9fc8daedef09aa4f62c1faae05de613d7))
* **grant:** the roster shows a grant's note once a grant has one ([41b344a](https://github.com/this-is-tobi/rta/commit/41b344a14a2870318ec05a109f03b26e88df9903))
* **grant:** the whole-plugin warning names the revoke that takes that grant alone ([365eca6](https://github.com/this-is-tobi/rta/commit/365eca66163abe5eef51712ae1558187e158e233))
* **kv:** a call that ends while it waits for the passphrase turn gives it up ([5d32d3f](https://github.com/this-is-tobi/rta/commit/5d32d3fc8edefaa91a8773208ff7658e94f94d5c))
* **kv:** a mistyped key is answered with the nearest one, and a tree knows a key from a folder ([c9fae07](https://github.com/this-is-tobi/rta/commit/c9fae07c4493dd9a14d2a8138f08034b051fb929))
* **mcp:** a call the client cancels while it runs is recorded as cancelled ([9c3d795](https://github.com/this-is-tobi/rta/commit/9c3d795ca7a176cd7e6faceaef514ff5a52064db))
* **mcp:** a client on the newest protocol revision is recorded as connected ([666bc0a](https://github.com/this-is-tobi/rta/commit/666bc0a94e1565756646e42dce0b8f1748dcd820))
* **mcp:** a config that breaks after profiles were written keeps them in force ([fb713aa](https://github.com/this-is-tobi/rta/commit/fb713aa48462009c42e81e1e56388b586ef62833))
* **mcp:** oidc discovery and signing keys are fetched only over https ([b49545f](https://github.com/this-is-tobi/rta/commit/b49545fc731d0bc30a147bb149d36afa188ddca4))
* **net:** a send over tls writes only to a peer whose certificate checks out ([59d54f1](https://github.com/this-is-tobi/rta/commit/59d54f19cdb78cc698fa58b51083f172807b1b83))
* **note:** a due date is said back as the day it was read as ([94623b4](https://github.com/this-is-tobi/rta/commit/94623b41735675d71db4f49ed9f03ae786065fc9))
* **pkg:** a first install says when the shell will not find what it placed ([7ee4b65](https://github.com/this-is-tobi/rta/commit/7ee4b6586001902c473f7f3291d41fa5e1150c4a))
* **pkg:** a tool without --version is read from its store, and an upgrade never replaces a link ([d2f9389](https://github.com/this-is-tobi/rta/commit/d2f93892f54454a69e90c652099db1a61cc0beef))
* **pkg:** an update macOS offers is not a reboot owed ([d5a2db1](https://github.com/this-is-tobi/rta/commit/d5a2db14f725afb95db36ce94f9f8e2e1792a047))
* **pkg:** every manager is asked from the home directory, wherever rta was started ([7053c92](https://github.com/this-is-tobi/rta/commit/7053c920f3f7ac48ca04f5f51b712f0c5ea96716))
* **pkg:** macOS's own Ruby is not a package manager of yours ([628533f](https://github.com/this-is-tobi/rta/commit/628533f3d44f436386d9f4deb71258aac3bea30d))
* **plugin:** a dry-run sweep says what would happen, not what did ([d5fa796](https://github.com/this-is-tobi/rta/commit/d5fa796d2297c5dd6b7c18536c7a0cca89217a62))
* **plugin:** a request owns every list it holds ([cba8dc5](https://github.com/this-is-tobi/rta/commit/cba8dc58e8e3f4b63df52bda379fd98c0e04e187))
* **render:** -o yaml parses whatever a value or a column name begins with ([f50627b](https://github.com/this-is-tobi/rta/commit/f50627b6c690ca740aca06a09e619768bd83ca67))
* rta's own downloads and lookups never follow a redirect down to plain http ([968c940](https://github.com/this-is-tobi/rta/commit/968c9407a3994bccdd2f761cf01c0dbac5608eb1))
* three slips on the consent path, said the way the operator meets them ([10a6a47](https://github.com/this-is-tobi/rta/commit/10a6a4753a7216957770ad102a521e176bc60322))
* **tui:** a revoke names the grant it took back, and a row's key on a page with no row says so ([dda11ce](https://github.com/this-is-tobi/rta/commit/dda11ce067821e6a46fe23ab9d58a522f83395da))


### Performance Improvements

* **agentlog:** verifying the record holds no agent's call up ([05824b0](https://github.com/this-is-tobi/rta/commit/05824b0e6c7bb7c633efa5af01469d40d4b2288b))
* **agent:** the log counts the record's calls without decoding them ([2382b0f](https://github.com/this-is-tobi/rta/commit/2382b0f7373967d8f40e3e34c3ee6111b909d8c1))
* **config:** each configuration file is parsed once, not three times ([771c41f](https://github.com/this-is-tobi/rta/commit/771c41fbffe8a705405ad793a1ee4521bde47886))
* **mcp:** a call reuses the parse of configuration bytes it has already read ([df6421e](https://github.com/this-is-tobi/rta/commit/df6421ee0d4baf58fb6ce6b2fb308ce876b09166))
* **note:** a note list reads the store once, not once per row ([ee6267f](https://github.com/this-is-tobi/rta/commit/ee6267fca1c483b761b75611c86228db762cd1ff))


### Code Refactoring

* a function nothing calls and forwarders that only rename are gone ([a41881f](https://github.com/this-is-tobi/rta/commit/a41881f77c90ec37a278cca15a6356776f6966cb))
* **agentlog:** the ledger's Clip is format.Head with a mark, not a third cutter ([49694eb](https://github.com/this-is-tobi/rta/commit/49694ebee3194855d354bb95050c48f342fe475b))
* one digest cut and one pin floor, held by the registry ([6d72121](https://github.com/this-is-tobi/rta/commit/6d7212130dcb0dd6a3d4a70c11a7fb50e14c0ce1))
* **procgroup:** one bound on the pipes a forking program may hold ([510cd0d](https://github.com/this-is-tobi/rta/commit/510cd0d91b65dfc1b1fbdb244cc0740fccf0d75a))
* **textclean:** the proxy masker is textclean.Userinfo, one rule for a URL-valued setting ([c882782](https://github.com/this-is-tobi/rta/commit/c882782b55013517786640d197c081e04e9a11c9))
* the characters a declaration refuses and a result loses are one set ([e86387c](https://github.com/this-is-tobi/rta/commit/e86387cdca086215f1c94eb108dac073feb32a38))


### Dependencies

* **deps:** rta builds with Go 1.27.4, which fixes a net/http advisory it reaches ([60f8d43](https://github.com/this-is-tobi/rta/commit/60f8d4357070f2e7f09b28de1db869f00b512b4f))
* **deps:** update go toolchain to v1.27.4 ([6e74743](https://github.com/this-is-tobi/rta/commit/6e7474384c3c3cdf01c1935f88fd0def52aec437))
* **deps:** update golang.org/x/crypto to v0.59.0 [security] ([dbb94ed](https://github.com/this-is-tobi/rta/commit/dbb94ed55b3397acf19ac54de9651adffc2360c6))

## [0.59.0](https://github.com/this-is-tobi/rta/compare/v0.58.0...v0.59.0) (2026-11-07)


### ⚠ BREAKING CHANGES

* **mcp:** an --oidc-issuer command line now needs --oidc-resource, the exact URL MCP clients are configured with; without it the server refuses to start. The chart supplies it from host or auth.oidc.resource.
* **plugin:** plugin.Field.TLSAdjacent and rta.v1.Field.tls_adjacent (16) are removed, so source that names the field no longer compiles. A plugin built on an older SDK that still sets it keeps loading, since the host ignores the unknown tag, and loses only the host's refusal of a CA beside a forward, which that build then leaves unread. `rta plugin upgrade` to a current build cures it.

### Features

* **codec:** b64, hex and url read their value from a pipe, as jwt does ([568439e](https://github.com/this-is-tobi/rta/commit/568439efb38682a6a295dd4dc70c8109f5e9d64a))
* **grant:** a grant on a whole plugin that destroys or reveals asks first ([2507802](https://github.com/this-is-tobi/rta/commit/25078028670752ff8d300066001a6048bff3cca1))
* **kv:** a tree is narrowed to one folder, as the listing is ([0da4e1e](https://github.com/this-is-tobi/rta/commit/0da4e1ec2d73825af071d6cb97b55961a6515ef3))
* **mcp:** --area lists only the tools of the areas an operator names ([3a15e3b](https://github.com/this-is-tobi/rta/commit/3a15e3bd462fa3395d2fb00a1aed205fac77029e))
* **mcp:** publish protected resource metadata for an oidc issuer ([f516cb5](https://github.com/this-is-tobi/rta/commit/f516cb5e99c16ef2fa5afaae7a64d6753838fcec))
* **plugin:** every upgrade receipt names what it left on the build it replaced ([510423e](https://github.com/this-is-tobi/rta/commit/510423e803605e01602c45cf79c991e3e8c8f603))
* **plugin:** index manifests carry an apiVersion and inert annotations ([224d2c4](https://github.com/this-is-tobi/rta/commit/224d2c4d46282bd2ab247da7ef934679fc03aa22))
* **tui:** a call typed into the search bar fills its form ([500f7f8](https://github.com/this-is-tobi/rta/commit/500f7f8f8138c3e5acbae47c09816466f4619ae9))
* **tui:** the M key shows more rows of a table cut at its limit ([525dcc6](https://github.com/this-is-tobi/rta/commit/525dcc635cba6befbfa2d68474753596bc4769d7))
* **view:** json and yaml tables carry a records array, one object per row ([77e3819](https://github.com/this-is-tobi/rta/commit/77e3819edbb0d3308f55872f4ffabdc5f941a1c3))


### Bug Fixes

* **audit:** the deny block names plugin upgrade and plugin index ([57ad9ad](https://github.com/this-is-tobi/rta/commit/57ad9adf144237cc9a78b73f430c5765a2f571e1))
* **kv:** a passphrase store at rest is ok — locked, not a warning ([3cd2dfa](https://github.com/this-is-tobi/rta/commit/3cd2dfa57c34d010770f441d6a5e363480ebb394))
* **kv:** nothing to unlock says which of its causes holds ([814e9b7](https://github.com/this-is-tobi/rta/commit/814e9b7a968f03bddbf2a5299157dae71693893a))
* **kv:** passphrase derivations take turns, so calls side by side cannot exhaust memory ([d9debf4](https://github.com/this-is-tobi/rta/commit/d9debf4a19452baa36c87e11bd6323543567ff3d))
* **mcp:** a credential holds at most 16 sessions on the HTTP listener ([9540bf1](https://github.com/this-is-tobi/rta/commit/9540bf1bdbec8b1420be57e73e99bbd53bf0bd99))
* **paths:** a relative XDG_DATA_HOME is ignored, as the specification says ([6339676](https://github.com/this-is-tobi/rta/commit/633967609c73ef4e54e979708f3402a819ac7ed1))
* **plugin:** a named path is held to its rules at every launch, not once ([3fac371](https://github.com/this-is-tobi/rta/commit/3fac3713c1413e3cf84329f9bd497a8340cb3885))
* **profile:** a forward frees a TLS-adjacent key from the command line too ([2a83926](https://github.com/this-is-tobi/rta/commit/2a83926911ff8e7592d740c43aa407c0f19ae650))
* **tui:** a new store asks for its passphrase twice, and esc on its question goes back ([cd15bd8](https://github.com/this-is-tobi/rta/commit/cd15bd888dc8b610751be8605e2fc1aab90115cd))
* **tui:** a tab asks a plugin's service nothing that its run would not ([2555e36](https://github.com/this-is-tobi/rta/commit/2555e36f636725e92b27fb1b15f09d0a5534f203))
* **tui:** a tile whose answer turns old keeps its height ([16a60ff](https://github.com/this-is-tobi/rta/commit/16a60ffffc4925765e70ee2954191ea981535760))
* **tui:** a toggle's yes and no sit at the left, under its question ([0e339bd](https://github.com/this-is-tobi/rta/commit/0e339bd639bb2703b32457957733351c904231a5))
* **tui:** the last box of a first stage names its step once ([a703441](https://github.com/this-is-tobi/rta/commit/a7034412e56137d76a487a8f61f11e0d8db6fb13))


### Performance Improvements

* **mcp:** cut the built-in tools/list from 97,441 to 80,216 bytes ([acb4aeb](https://github.com/this-is-tobi/rta/commit/acb4aeb89046aef9a9610ed69cd1a6517a93f51a))
* **plugin:** completion hashes only the plugins under the word it completes ([bdaf4b2](https://github.com/this-is-tobi/rta/commit/bdaf4b2f3c167c443931d67616bb3e3cfa581b66))
* **tui:** a click works the dashboard's layout out once ([6367c45](https://github.com/this-is-tobi/rta/commit/6367c4531b958f92bbf860341d04ccd9dcd3abad))


### Code Refactoring

* **kv:** kv edit opens the editor through internal/editor ([ad2f234](https://github.com/this-is-tobi/rta/commit/ad2f234f53988d25ccc3c2f2c5bb3994edc78de0))
* **mcp:** the bridge bounds an entry's fields with agentlog.Clip ([9283383](https://github.com/this-is-tobi/rta/commit/9283383e5205b09eb41af32631917c0f039352f1))
* one process-group rule for every program rta starts ([31c64e3](https://github.com/this-is-tobi/rta/commit/31c64e3511a0c1a514a6b256ec5d1d3424f3c4ca))
* **plugin:** remove Field.TLSAdjacent and reserve wire number 16 ([8cb63ed](https://github.com/this-is-tobi/rta/commit/8cb63ed2a2d0f3f9f5385061f8e6225d2c05daa1))
* sorted keys are slices.Sorted(maps.Keys(m)), not nine helpers ([f62c4c3](https://github.com/this-is-tobi/rta/commit/f62c4c3e10d18a5fdbd91f785f37978bc53d2ab0))

## [0.58.0](https://github.com/this-is-tobi/rta/compare/v0.57.1...v0.58.0) (2026-11-03)


### ⚠ BREAKING CHANGES

* **chart:** the chart is rta, at oci://ghcr.io/this-is-tobi/charts/rta, not rta-chart. A release installed from rta/rta-chart sets nameOverride: rta-chart before it upgrades to this chart, or its objects are renamed and its data volume is replaced. Versions up to 0.42.1 stay at ghcr.io/this-is-tobi/rta/rta-chart.

### Code Refactoring

* **chart:** the chart is named rta and lives in charts/rta ([8c689d0](https://github.com/this-is-tobi/rta/commit/8c689d0e064b349ad09681a00f54d8aa302a96ba))


### Dependencies

* **make:** the chart schema is generated the way CI generates it ([82d1e35](https://github.com/this-is-tobi/rta/commit/82d1e359276a5f82d11bc3ea5b6e6692863dd93d))

## [0.57.1](https://github.com/this-is-tobi/rta/compare/v0.57.0...v0.57.1) (2026-11-02)


### Dependencies

* **deps:** update gcr.io/distroless/static-debian13 to 25ac8f0 ([a0f0e60](https://github.com/this-is-tobi/rta/commit/a0f0e604082a6930313e937c3a2cb36290f5c58e))
* **deps:** update go modules ([e980583](https://github.com/this-is-tobi/rta/commit/e980583562f01ded291942af7eda220e08489b94))
* rta builds with Go 1.27.3 and keeps macOS's own certificate verifier ([d492155](https://github.com/this-is-tobi/rta/commit/d492155441019be97820d0d21412cffa3b625eb0))

## [0.57.0](https://github.com/this-is-tobi/rta/compare/v0.56.0...v0.57.0) (2026-11-01)


### ⚠ BREAKING CHANGES

* **view:** a timestamp value is no longer always RFC 3339: a program reading values must also take 2026-10-31T14:02:05 and 2026-10-31, which say the source gave no zone. eol's dates are valued as 2026-10-31 where they were 2026-10-31T00:00:00Z.

### Features

* **view:** a time with no zone is valued as one, and a date as a day ([b5d77e4](https://github.com/this-is-tobi/rta/commit/b5d77e482eac75ecf7bd9c93515864d7a1edff64))

## [0.56.0](https://github.com/this-is-tobi/rta/compare/v0.55.0...v0.56.0) (2026-11-01)


### ⚠ BREAKING CHANGES

* **cli:** a csv header of a size, a duration or a percentage column carries its unit: "Size (bytes)" where it was "Size".

### Features

* **cli:** a csv header says the unit its column's values are in ([32ef448](https://github.com/this-is-tobi/rta/commit/32ef44841bfa03794b845c5effdb694b697faec2))
* **format:** a label clips to its characters, and a Kubernetes quantity reads as its number ([31d2853](https://github.com/this-is-tobi/rta/commit/31d2853e53df68c7ce9cac0247c9ee35146dacae))
* **plugin:** a path made absolute, an endpoint's host, and a DNS hint for the host alone ([6263dc8](https://github.com/this-is-tobi/rta/commit/6263dc83929d0c84fc5861133629dafed263b100))
* **tui:** the sorted column is marked on its heading, and a page sorts any of its tables ([f88669f](https://github.com/this-is-tobi/rta/commit/f88669f7d51986d714c5e29ca168ea0ab96cdf42))
* **view:** plain rows, sizes in their producer's spelling, and one could-not-read line ([29d14a4](https://github.com/this-is-tobi/rta/commit/29d14a4ffbe3069f29c92a24d38487360fb4fe91))


### Bug Fixes

* **cli:** csv writes the value a cell's text holds, as json does ([2d35d1c](https://github.com/this-is-tobi/rta/commit/2d35d1c035fc57d2a13da6b857cdc8aff2b2dd11))
* **git:** log and blame write a commit's time in the reader's zone ([9f2dfcf](https://github.com/this-is-tobi/rta/commit/9f2dfcfef7b8934c5da7c878f58dc87f19f230a4))
* **tui:** a sort keeps ties in order, puts what is done last, and offers what it can sort by ([56af5e5](https://github.com/this-is-tobi/rta/commit/56af5e55dcfd920906f514f8dcab1278600f723d))
* **tui:** a sorted result keeps the cursor on its row, through a refresh and back from a drill-down ([6ec291b](https://github.com/this-is-tobi/rta/commit/6ec291b88e7ddbcdb1df01da2c8eb3f4cbb97a56))
* **view:** a number keeps all its digits in a page's json, in yaml and in csv ([b911fca](https://github.com/this-is-tobi/rta/commit/b911fcab6b1ce6576d3e95fe038b99baec4bf614))
* **view:** values stay on their rows, an empty list writes them, and Init: is valued by its state ([8c3ae6d](https://github.com/this-is-tobi/rta/commit/8c3ae6d8e4c0a0a5a7d8363ffd08b068252b7f13))

## [0.55.0](https://github.com/this-is-tobi/rta/compare/v0.54.0...v0.55.0) (2026-11-01)


### ⚠ BREAKING CHANGES

* **mcp:** a table in an MCP answer has no "values". A program that read them there runs the same command with -o json.
* **tui:** a result's table sorts by any of its columns
* **view:** a status, count or time with no value is valued from its text

### Features

* **plugin:** a strict plugin reads a path you name for it ([72c172b](https://github.com/this-is-tobi/rta/commit/72c172bf764dde3958ab7fb2d753f0535304674f))
* **tui:** a result's table sorts by any of its columns ([c2ab513](https://github.com/this-is-tobi/rta/commit/c2ab51374877a83dc0d895831cb02057a6b75915))
* **view:** a status, count or time with no value is valued from its text ([e46bc37](https://github.com/this-is-tobi/rta/commit/e46bc3734602729d9c563d39d7275f3395e5e9a7))


### Performance Improvements

* **mcp:** an answer sends a table's rows without their values ([3f89f07](https://github.com/this-is-tobi/rta/commit/3f89f076da55fa446108e18ce70c4031d3c26a51))


### Code Refactoring

* **tui:** the copy and the tile pickers are one picker ([adce72c](https://github.com/this-is-tobi/rta/commit/adce72c3132b4576550f9fce27545cc0be59f944))

## [0.54.0](https://github.com/this-is-tobi/rta/compare/v0.53.0...v0.54.0) (2026-11-01)


### ⚠ BREAKING CHANGES

* **docker:** RTA_ALLOW_PLUGINS is now RTA_PLUGIN_ACCESS, and the chart's serverDefaults.plugins.allow (and servers.<name>.plugins.allow) is now plugins.access. Either old name is refused.
* **plugin:** a plugin manifest with a signature: key is refused, the install and upgrade reports and rta.lock carry no signature, and cosign is no longer an external tool rta runs.
* **operator:** over the operator channel, grant list shows only the grants naming the server's own agent, grant revoke takes back only those, and grant allow or grant revoke naming another agent is refused.

### Features

* every built-in table fills the values its columns' kinds name ([457eedb](https://github.com/this-is-tobi/rta/commit/457eedb504da5d58f9044d4c5731969dd9a88565))
* **view:** a table carries each cell's value beside its text ([a31210c](https://github.com/this-is-tobi/rta/commit/a31210c4a1958b34ab0d55bbd9eec2ce4b7bfb09))


### Bug Fixes

* **operator:** a server's operators reach its own agent's grants, not another's ([4f9545b](https://github.com/this-is-tobi/rta/commit/4f9545ba3b78b457fe7996cfa0b84de97e4d50e8))


### Code Refactoring

* **docker:** the entrypoint's variable and the chart key are named for plugin access ([e289124](https://github.com/this-is-tobi/rta/commit/e28912495e5f54d013c6be531aa1df4deea34fcf))
* **plugin:** a manifest states no signature, which no plugin could satisfy ([04be6ca](https://github.com/this-is-tobi/rta/commit/04be6cab4d9f46d644eb3d0a08897c3d4d16d30a))

## [0.53.0](https://github.com/this-is-tobi/rta/compare/v0.52.0...v0.53.0) (2026-11-01)


### ⚠ BREAKING CHANGES

* **config:** a plugin whose plugins: section is pinned to another build than the installed one, or not pinned, no longer runs on its defaults. Its calls are refused until `rta config repin --plugin <name>`, or a corrected heading, points the section at the installed build.
* **plugin:** `rta plugin allow` and `rta plugin disallow` are now `rta plugin access add` and `rta plugin access rm`; listing is `rta plugin access`, and the error codes are plugin.access.* instead of plugin.allow.* and plugin.disallow.*. A Claude Code deny list holding `Bash(rta plugin allow:*)` needs `Bash(rta plugin access:*)` instead; `rta audit clients` prints the current list.
* **agent:** `rta agent allow` is now `rta agent approve`; the capability agent.allow is agent.approve, and its error codes are agent.approve.* instead of agent.allow.*.

### Features

* **agent:** a parked call is approved, not allowed ([e5bb571](https://github.com/this-is-tobi/rta/commit/e5bb5711df2a6a5fafe68524ec8aaa8eda46c8d4))
* **config:** confine is a key `rta config set` takes ([0cbf56d](https://github.com/this-is-tobi/rta/commit/0cbf56dc1e4834936615f9003818f0eaef32b6b2))
* **config:** rta config repin points a plugins: section at the installed build ([f55bee1](https://github.com/this-is-tobi/rta/commit/f55bee16fb0c1b94010beab633887e03a4a9333d))
* **plugin:** what a plugin may read is its access, given with access add ([1fa0468](https://github.com/this-is-tobi/rta/commit/1fa0468ea129d0d08c61f79de88716c1545369e3))
* **sdk:** sdktest.Nowhere, an address a dry run fails the suite by reaching ([4513adf](https://github.com/this-is-tobi/rta/commit/4513adf81dd050771b9c70ec3f9c90a2bcb0940b))
* **tui:** enter on the last required box answered finishes the form ([1e00700](https://github.com/this-is-tobi/rta/commit/1e0070026bfbb139c3fddfa2c021870833d012b5))


### Bug Fixes

* **config:** a plugins: section rta cannot apply refuses its plugin's calls ([ec6f66b](https://github.com/this-is-tobi/rta/commit/ec6f66b7e0b066f82b322c2a1bade6e6b5ab4319))
* **grant:** a refusal over a profile names the capability it refused ([98cf895](https://github.com/this-is-tobi/rta/commit/98cf89589e5009d498706f1226b3ba8dfdab8dcf))
* **help:** a command's own --version is listed in its flags ([a1776aa](https://github.com/this-is-tobi/rta/commit/a1776aa7bf1f7ed9b0a0f41a598fcb07c9d8c057))
* **kv:** the first store's question reads the whole line it is answered with ([dc9d161](https://github.com/this-is-tobi/rta/commit/dc9d161a11b8e9bb87eeab9e649c6280b157aa16))
* **mcp:** an unusable profile is refused as that, not as a missing grant ([9308134](https://github.com/this-is-tobi/rta/commit/93081344f60c76af0611093dde5176663b3df553))
* **paths:** a trust anchor's directories are held to what the file is ([6458130](https://github.com/this-is-tobi/rta/commit/64581300f3ec2765a570109a4c0b86fbe30d760f))
* **plugin:** a file strict keeps from a plugin is named as the setting's refusal ([3bd8869](https://github.com/this-is-tobi/rta/commit/3bd8869ac0fc8701dd94f7774feb158ea16a62d5))
* **plugin:** dev, new and doc say what a profiled read and an installed plugin do ([50da195](https://github.com/this-is-tobi/rta/commit/50da19574425b1e8a58290a02280f7a21f0a8d1a))
* **pluginhost:** strict refuses a call naming rta's own file in a granted place ([43ddf8c](https://github.com/this-is-tobi/rta/commit/43ddf8cba1496ca820bc1aef077b9953f9ef879e))
* **render:** laying out one long line costs its length, not its square ([a4570bd](https://github.com/this-is-tobi/rta/commit/a4570bdc21b9d3eeea9e0f518e89420b99414ea4))
* **sdk:** a dry run that reads to describe the call can waive the connection check alone ([963d3aa](https://github.com/this-is-tobi/rta/commit/963d3aaeb9134a5005a894fe68ed5d901a99bd4f))
* **sdk:** a page's section runs with the defaults its capability declares ([3223e32](https://github.com/this-is-tobi/rta/commit/3223e320373ba98e667287d366b7ff330bc2f5e7))
* **sdk:** a Skip that waives nothing fails sdktest ([59ee4e7](https://github.com/this-is-tobi/rta/commit/59ee4e793c52205387eae96f7ac47a04406750bd))
* **sdk:** a WithInputs key that names nothing fails the suite ([b97566d](https://github.com/this-is-tobi/rta/commit/b97566d45b67d1e38764a08ea4fa6e4d63b99a13))

## [0.52.0](https://github.com/this-is-tobi/rta/compare/v0.51.1...v0.52.0) (2026-10-31)


### ⚠ BREAKING CHANGES

* **operator:** over the operator channel, lock add and lock rm refuse an agent or an operator the server does not own, a server started without --as owns no agent, and lock list shows only the locks that apply to the server asked.
* **operator:** rta operator status without --server asks for the operator key's passphrase, at a terminal or in the TUI's masked box.
* **mcp:** rta mcp install and rta init register servers with --consent. Running rta mcp install again over an existing registration replaces it with one that asks; --no-consent keeps a registration that refuses.
* **plugin:** Page.Add(title, c, values), Page.AddAs(id, title, c, values) and Page.Run(c, values) take a plugin.Capability in place of a Handler and a Safety.
* **plugin:** a plugin hint that passes a string such as "<path>" as an Arg's value, or to InputTo or SettingTo, now prints it quoted on a command line ('<path>'). Pass plugin.Placeholder("path") to keep it bare.

### Features

* **kv:** the first store asks whether a passphrase or a key file locks it ([349243e](https://github.com/this-is-tobi/rta/commit/349243e529e88dd7a64a0375d67565c6359e2138))
* **mcp:** a server rta mcp install registers asks you instead of refusing ([1d93b85](https://github.com/this-is-tobi/rta/commit/1d93b853c3f728ad69d56a922e1f97496045d9db))
* **note:** note edit empties the fields clear names, the body among them ([4008ad3](https://github.com/this-is-tobi/rta/commit/4008ad32d086814b7296d05890488e6fe40bde2e))
* **plugin:** confine: strict holds each plugin on Linux to what it needs, with Landlock ([f2ad155](https://github.com/this-is-tobi/rta/commit/f2ad15539b59f127d35575b38ce395b9dcf62975))
* **plugin:** under strict, a call that names a file is refused before the plugin is sent it ([62892e6](https://github.com/this-is-tobi/rta/commit/62892e604a1e785f7b75637ffb3723e3bed05450))


### Bug Fixes

* **agent:** a refusal the operator answered is no longer pending ([2b1bbd3](https://github.com/this-is-tobi/rta/commit/2b1bbd3a285814ea87f9762627f15c19985121b7))
* **audit:** an answer from osv.dev is read only as far as any real one goes ([1d4e38c](https://github.com/this-is-tobi/rta/commit/1d4e38cff2e2ec7fa7255c5514329eeaad8ef366))
* **cert:** an https:// target's chain is verified for the host it names ([8705906](https://github.com/this-is-tobi/rta/commit/870590619f8dbf7c26737e695823be555b7d85dc))
* **cert:** an IPv6 address that names no port is dialled at 443 ([7665c11](https://github.com/this-is-tobi/rta/commit/7665c1155bf05b2cd258daa3dd65f0be86fb70f5))
* **fs:** a usage scan bounded by a depth says what it left out of its sizes ([8ba274b](https://github.com/this-is-tobi/rta/commit/8ba274b7daa6e700cfc445d6ee532a8aa3d3db6a))
* **grant:** a mistyped grant target is offered the closest capability ([29d573b](https://github.com/this-is-tobi/rta/commit/29d573b445e7a55651e4c4ffa398b005645c01a2))
* **grant:** a remote dry run is the server's draft, with the plugin build and connection pin ([64c0370](https://github.com/this-is-tobi/rta/commit/64c0370975403ffa312e7693754f9efa694a26fd))
* **guard,operator:** an unlock refuses a verification key its passphrase does not unlock ([0016533](https://github.com/this-is-tobi/rta/commit/001653390757598bdef9144b0d3566f3e2fbd1a3))
* **help:** a capability the help names is spelled as the command that runs it ([eb07a31](https://github.com/this-is-tobi/rta/commit/eb07a31812e675db28f1ecadb4ea77483bae269d))
* **help:** a command's help leads with how to type it, and ends with the details ([7b93608](https://github.com/this-is-tobi/rta/commit/7b93608d63d9fe767993c183a96459c25e5d70eb))
* **http:** a dry run masks every header named for a credential, by the history's rule ([04102b8](https://github.com/this-is-tobi/rta/commit/04102b83d0fc091c982e14ba476a1f2da513a849))
* **http:** a loopback refusal names local-network, so the form opens again on it ([a1aa137](https://github.com/this-is-tobi/rta/commit/a1aa137f966b211c8f8b633f59fbdb3f26e82391))
* **http:** over MCP a certificate refusal hands the chain to the operator, not to cert_chain ([675560d](https://github.com/this-is-tobi/rta/commit/675560d36c95fc9a6c6ce2eeb69422272e9aa55a))
* **kv:** an agent that cannot open the store is told of the better lock too ([2ba0856](https://github.com/this-is-tobi/rta/commit/2ba085660af4cdbee0b589077adf1860d58c0c07))
* **kv:** an edited value is held to the 16 MiB an entry holds, and so is the TUI's ([9e14966](https://github.com/this-is-tobi/rta/commit/9e1496693241a310bb90eaa49b37841919c09ecf))
* **mcp:** a token file refused at startup is named by its line, never by a word of it ([0355866](https://github.com/this-is-tobi/rta/commit/0355866826685b93dd464b3e5352927ff3f023c9))
* **net:** a forced resolver set over a symlink says the link is gone ([662bd4f](https://github.com/this-is-tobi/rta/commit/662bd4f68aa9e78f4044aa48ca21a6273eb2d328))
* **net:** a port scan looks its host up once, and a failed lookup is never "closed" ([feb5ffb](https://github.com/this-is-tobi/rta/commit/feb5ffb0eacd1cb1726cfec2f85b372864db4f12))
* **operator,mcp:** a roster, token file or remotes.yaml owned by another account is refused ([4a54e04](https://github.com/this-is-tobi/rta/commit/4a54e04c4f6bb2ae36226cc05cce0b9cf17c2add))
* **operator,pkg:** remotes.yaml refuses YAML anchors, and go install is never handed a flag ([33b7678](https://github.com/this-is-tobi/rta/commit/33b767895ffcb4127eb411769c3afc3f03cdd2d3))
* **operator:** a flood of challenges no longer pushes out an operator's ([2f035b6](https://github.com/this-is-tobi/rta/commit/2f035b6a805ce5951679da0173362facd9c6704f))
* **operator:** a server's operators lock what that server owns, not another's ([1391923](https://github.com/this-is-tobi/rta/commit/1391923e1fb18c6405488ab9f82f5c20198cce1a))
* **operator:** the roster line to paste is made from the key the passphrase unlocks ([703844b](https://github.com/this-is-tobi/rta/commit/703844b2172fe883a840655959acae2969fd2c79))
* **passkey:** a verification key is 32 bytes in one spelling, and both state files hold to it ([97e9bad](https://github.com/this-is-tobi/rta/commit/97e9bad1646ed3da6fce23884f2431029cc33305))
* **pkg:** an API digest that is not a digest is read as none, not sliced ([f128691](https://github.com/this-is-tobi/rta/commit/f1286911a1141c4c93d9957af9bb36c64a7ca2af))
* **plugin:** a command acting on rta.lock refuses one it cannot read, before changing anything ([e0e2e13](https://github.com/this-is-tobi/rta/commit/e0e2e1393d4a2d43bef28bc11662737312969d2e))
* **plugin:** a page embeds a sibling by its declaration and refuses one a caller could not call ([d3b7195](https://github.com/this-is-tobi/rta/commit/d3b71955884c1bf18f00b157f4f5fa2e1bae5628))
* **plugin:** a value in angle brackets is quoted on a command line unless marked a placeholder ([42c42e1](https://github.com/this-is-tobi/rta/commit/42c42e1b6278b9b40372b9a397e93633d9a0da11))
* **plugin:** plugin remove and plugin index remove are named rm, as every removal is ([bf4a9dc](https://github.com/this-is-tobi/rta/commit/bf4a9dcbaf2f3fd303769e2b1503ae5e68083cbb))
* **plugin:** the store's key and a server's token file and roster are denied as rta's own ([87e6ae2](https://github.com/this-is-tobi/rta/commit/87e6ae22aebe3a00041bdd2509d236364ed280b6))
* **sdk:** a plugin refuses a path it derived over MCP, since no sandbox bounds it to the roots ([5372af4](https://github.com/this-is-tobi/rta/commit/5372af4439e6bf3354bd6a68d427a0b21a75a54a))
* **sys:** the overview grades the host's load over five minutes, not one ([30ae6ee](https://github.com/this-is-tobi/rta/commit/30ae6ee772a5e218ab025768ae12a957c8197507))
* **tui,explain:** a capability that reveals a value is called what it does, not "write" ([41e69e8](https://github.com/this-is-tobi/rta/commit/41e69e8213d47f55e062887f8d1f28a98f955269))
* **tui:** a live view's refresh lands only on that view, and every quit cancels the run in flight ([10ca7fb](https://github.com/this-is-tobi/rta/commit/10ca7fb20d792228256ff749228ee6aa87fcad5c))
* **tui:** a narrow band cuts the end of its name and draws its status whole ([16433d7](https://github.com/this-is-tobi/rta/commit/16433d7868483402019b0170718fdea40ef08f9f))
* **tui:** a run and a tab fetch the connection's credential off the update loop ([61386f7](https://github.com/this-is-tobi/rta/commit/61386f7d9cc82608d729c4d6f135f9ee14c38c28))
* **tui:** a secret typed into a form keeps its edges, as the CLI and an agent's call keep them ([95e0a8c](https://github.com/this-is-tobi/rta/commit/95e0a8cb37f02903bb063733acfe1528bf8ab510))
* **tui:** c on a tile runs the tile's own c action when the tile declares no copy ([79a126e](https://github.com/this-is-tobi/rta/commit/79a126ec1ba38de146ae15e7f1f4f7e70526305e))
* **tui:** esc walks back one screen, to the form and then to the search ([f8fef74](https://github.com/this-is-tobi/rta/commit/f8fef7478f68b81841a3c05b5276e00e7017f5f1))
* **tui:** every way off the theme screen starts the dashboard's refresh again ([d1f4f72](https://github.com/this-is-tobi/rta/commit/d1f4f726a8b5329c065b09d8faba81d5839933b3))
* **tui:** hiding one of several stated tiles of one capability removes only its own entry ([0816554](https://github.com/this-is-tobi/rta/commit/0816554c2119b4ee2be82686d39799b0245579e3))
* **tui:** leaving the U unlock form goes back to the dashboard it was opened on ([3a9bdbf](https://github.com/this-is-tobi/rta/commit/3a9bdbf52bab863cb97959056c826ff77d4f24a6))
* **tui:** paging a list moves its cursor with the pane, so an action acts on a row on screen ([45c24a1](https://github.com/this-is-tobi/rta/commit/45c24a1c55840c11f03ecb242da5226e6e9a55dc))
* **tui:** the dashboard opens on its first tile, not on a search line that looks like a box ([0e77b28](https://github.com/this-is-tobi/rta/commit/0e77b2885189e5364cbef296cb57af4b1f4489f1))
* **tui:** the delete question names the profile or plugin key as a listing shows it ([367af83](https://github.com/this-is-tobi/rta/commit/367af83e398ce265b1bcbb961a6ec3b77b3233fc))
* **tui:** the lines left under the dashboard go to the tiles cut short ([6c3c5a6](https://github.com/this-is-tobi/rta/commit/6c3c5a6b174b106198c82ca7ae7a3e39889d43d8))
* **tui:** the plugin bar says t takes approval back where it does, and teaches no key that refuses ([41b99f5](https://github.com/this-is-tobi/rta/commit/41b99f58ada1189c4c9fc657f58d94f4b38f251c))
* **tui:** the profiles pane says u switches off on the environment that is on ([9c0e2e9](https://github.com/this-is-tobi/rta/commit/9c0e2e9a70976f2fdb94f7127b962350c3d4293e))


### Performance Improvements

* **sys:** ps reads the machine's memory once per listing, and each process's once ([dedf784](https://github.com/this-is-tobi/rta/commit/dedf7843246c1aa32654d3604d4a94aecb3e1da7))
* **tui:** a dashboard paint works its layout out once and draws no list row past what a tile shows ([f73f615](https://github.com/this-is-tobi/rta/commit/f73f61575fc46f373dbbfab2a56178a5c7257ce2))


### Code Refactoring

* **cli:** markdown is drawn by rta's own renderer, and glamour is gone ([635ca8e](https://github.com/this-is-tobi/rta/commit/635ca8ef4130eac65ebc4f05f24cd626b6ab33b4))


### Dependencies

* **deps:** update golang.org/x/net to v0.62.0 [security] ([3153b57](https://github.com/this-is-tobi/rta/commit/3153b57f51558a2a93200dd6c0d55fb5316bd38f))

## [0.51.1](https://github.com/this-is-tobi/rta/compare/v0.51.0...v0.51.1) (2026-10-27)


### Bug Fixes

* **agent:** a --ttl answer builds its grants with grant allow's builder and its checks ([a414339](https://github.com/this-is-tobi/rta/commit/a414339ec16f3a62a7f7d2724eb6e36ebee13460))
* **agent:** allow --role asks the ceiling before issuing the role, and reports a role it issued ([3e89dec](https://github.com/this-is-tobi/rta/commit/3e89decf5d93ccd975bfcafbd46efd5cfa1819cc))
* **agentlog:** a cut record stays broken after the next call instead of healing ([9ecae64](https://github.com/this-is-tobi/rta/commit/9ecae640bc8924a36ec5429ecde953bd0cd87336))
* **agentlog:** no key is minted while any file of the record is left ([ca3ef74](https://github.com/this-is-tobi/rta/commit/ca3ef7420a7aaffc060c42a56757d5807d706efe))
* **app:** a config that does not load is reported with its hint and cleaned at startup ([706de88](https://github.com/this-is-tobi/rta/commit/706de88ef823b7446a858ef15f4b4acb623036eb))
* **app:** each target of a fan-out is run by the single call's own code ([8f9f7b4](https://github.com/this-is-tobi/rta/commit/8f9f7b46b80170178582aa0fe1c1efea4d9971cc))
* **app:** every command refuses a passphrase on the command line, before it runs ([c421c49](https://github.com/this-is-tobi/rta/commit/c421c499a3fe2a5a1f34f88b8b79ec4828266195))
* **app:** the startup notice shows an untrusted plugin's name quoted, not as raw bytes ([86f0109](https://github.com/this-is-tobi/rta/commit/86f0109b18e83d2aeba50de0aefb459f3b2ebc47))
* **config:** a refusal or a card names the drop-in that states what it is about ([e7e8f57](https://github.com/this-is-tobi/rta/commit/e7e8f5705eabdba20a1ee6cb468d2ad8a36e9fd1))
* **dashboard:** adding a tile again with a number or a list input is unchanged ([00be016](https://github.com/this-is-tobi/rta/commit/00be01642fb0732ddce923b6a4cb5ccd83b3f3cc))
* **doctor:** a config of drop-ins that do not read is an error, not "no config file" ([be9007f](https://github.com/this-is-tobi/rta/commit/be9007ff1386093d56726bd32da6c2804acf9f76))
* **doctor:** roles defined twice are named in order of their names, the same every run ([18d0b67](https://github.com/this-is-tobi/rta/commit/18d0b6705563c644bac6aefaa25c1e7df11c2303))
* **grant:** a refund keeps the rows other calls have spent, so their uses can still come back ([beba9e3](https://github.com/this-is-tobi/rta/commit/beba9e3766863e6c37c866d50d518894ad368729))
* **grant:** every guard transition clears the grants and changes the guard under one lock ([62498b7](https://github.com/this-is-tobi/rta/commit/62498b72e1abf82207df536e56aa9f29653be4b5))
* **grant:** the grant file is written compact, and says when the rate history is what fills it ([f615a77](https://github.com/this-is-tobi/rta/commit/f615a77135c41878247fb9e428a4819ec8e7e13c))
* **help:** dashboard views and sections no longer list --yes and --dry-run ([b026cb4](https://github.com/this-is-tobi/rta/commit/b026cb491c3b7d68bc6c234ef77d075e65dad163))
* **mcp:** a call is judged and filled from one config read, and an edit during consent refuses it ([ff90212](https://github.com/this-is-tobi/rta/commit/ff90212e4fb8263d024bfde41f072ea467e84f9d))
* **mcp:** a refused plugin's name is shown quoted at server start, not as raw bytes ([85f3dd3](https://github.com/this-is-tobi/rta/commit/85f3dd3fefe1645aa7f331390b437bc24c1bf920))
* **mcp:** an answer too large to cut to 80 KiB is recorded as withheld, not as revealed ([b3a3276](https://github.com/this-is-tobi/rta/commit/b3a3276dd7e80d7bd57be7eb3c70ca492140a14e))
* **plugindist:** an upgrade that offers a capability to agents is held back ([f6cfb94](https://github.com/this-is-tobi/rta/commit/f6cfb949e1010943acdca9c7976cba339997e711))
* **pluginhost:** a plugin reaches through the egress proxy the network requires ([f4e92c9](https://github.com/this-is-tobi/rta/commit/f4e92c9552096b670ac50a197250053df33556f9))
* **profile:** an instance is described by the key its plugin declares as the endpoint ([75bc046](https://github.com/this-is-tobi/rta/commit/75bc0467a95dd274e8204ed1a20a6fa1163c0bfc))
* **profile:** profile rm and doctor name a dashboard tile pinned to a profile that is gone ([7ea11ea](https://github.com/this-is-tobi/rta/commit/7ea11eaa973f75cd85813d8488e62abfc60bea2f))
* **profile:** profile rm names the drop-in it removed the profile from ([ffc354c](https://github.com/this-is-tobi/rta/commit/ffc354cd9de6d6fa5ffc60196a19e8ad98c4ea2c))
* **profile:** rta use and doctor write the time a switch has left as its badge does ([f8fac59](https://github.com/this-is-tobi/rta/commit/f8fac59057662ec21793df86c38bd8833f770bc9))
* **profile:** rta use says a selection file that does not verify holds every profile shut ([53a2da3](https://github.com/this-is-tobi/rta/commit/53a2da3fe2ee52e8012ca2fe00c5ed57b2a22ec2))
* **view:** a number's name is cleaned like every other string, and a plugin's must be a name ([8ba3391](https://github.com/this-is-tobi/rta/commit/8ba33917441b006371d85a1fd6d4aff54e270e14))


### Performance Improvements

* **app:** a command reads the configuration's files once ([80fb2d7](https://github.com/this-is-tobi/rta/commit/80fb2d7ca50a6f8fe4b92f1a413644e716d53af5))
* **mcp:** an answer is encoded once, and a cut is found without encoding the page per probe ([169d310](https://github.com/this-is-tobi/rta/commit/169d31068202812367d92db6c62a1f989a95f0e0))


### Code Refactoring

* **app:** one render-or-refuse closure, and the shared helpers in files of their own ([3ec86aa](https://github.com/this-is-tobi/rta/commit/3ec86aadfea096bbcd3713298ac37a695e39eba7))

## [0.51.0](https://github.com/this-is-tobi/rta/compare/v0.50.0...v0.51.0) (2026-10-26)


### Features

* **plugin:** plugin.PathInput says whether a path input is the box a read refusal names ([0b63c13](https://github.com/this-is-tobi/rta/commit/0b63c13c8aea2294b1c6989e117f45732ce634a6))


### Bug Fixes

* **audit:** a site that does not exist in DNS says so, and names the host ([0e5bfa5](https://github.com/this-is-tobi/rta/commit/0e5bfa5130d455a81c3c24bb905715da6da3def6))
* **cli:** a list flag or a one-letter flag swallowed says the flag needs a value ([ab82203](https://github.com/this-is-tobi/rta/commit/ab82203a3b79ba30b2e6d297601cbbdbabccea7a))
* **codec:** a URL escape that does not decode says how one is written ([3845d93](https://github.com/this-is-tobi/rta/commit/3845d93ac0effa8ef80517be7cc1a7cd9cd31c24))
* **fs:** a path through a file is no such path, and names the path ([90f67f7](https://github.com/this-is-tobi/rta/commit/90f67f7b1023ca8fa73d13e2b1f2bf9762cc9959))
* **git:** go-git 5.19.3 reads names it refused, so rta refuses the ones it cannot show ([d42c8eb](https://github.com/this-is-tobi/rta/commit/d42c8ebe79f7471161e50499328a95b5f7d5dd7c))
* **http:** a scheme the client does not speak is refused before the host is looked up ([7e3090b](https://github.com/this-is-tobi/rta/commit/7e3090b5bd0db949e4e119aace89b80a6edf3427))
* **kv:** a passphrase store refusing RTA_KV_IDENTITY says so, and names no box ([46b6363](https://github.com/this-is-tobi/rta/commit/46b6363de7112ec9f94aa106b1cfde05b76abde4))
* **kv:** one entry holds up to 16 MiB, and --file reads no further ([614eb4f](https://github.com/this-is-tobi/rta/commit/614eb4f42d54c7d254ca18d139f2a1c13dfb02bd))
* **kv:** the passphrase prompt refuses a short answer at once and does not send an empty one away ([1da76ca](https://github.com/this-is-tobi/rta/commit/1da76cada7fe24fef84952ad69c6223c99300998))
* **net:** a host in digits and dots that is no IPv4 address is refused before any lookup ([736aed9](https://github.com/this-is-tobi/rta/commit/736aed9b999114f68d4e0354e6f7c6b2b1aee788))
* **tui:** a refusal too long for the bar keeps its message whole and cuts inside the hint ([e0e570e](https://github.com/this-is-tobi/rta/commit/e0e570e0b5aab56e9919326852c577fe12f6a843))
* **tui:** alt+d with the cursor before the last character of a box no longer ends the program ([d34f22a](https://github.com/this-is-tobi/rta/commit/d34f22ae6d91c20bb45667c9e33c06c668d02061))
* **tui:** bubbles 2.2.1 ends the freeze on a word back in an empty box ([e439dac](https://github.com/this-is-tobi/rta/commit/e439dace2d20d5fc450d3a0272e59377cada706e))


### Code Refactoring

* **kv:** kv set declares no recipient, so its receipt never re-encrypts ([6bdb0c1](https://github.com/this-is-tobi/rta/commit/6bdb0c1ea6c09cc2f7fe4e3bbd72f61960695e69))


### Dependencies

* **deps:** go-jose, age, the MCP SDK and gRPC move to releases with hardening fixes ([9f20a83](https://github.com/this-is-tobi/rta/commit/9f20a838a61e0515e3cc5214212f2720b39d689b))
* **docker:** the narrow image moves to Debian 13's distroless, the full one to Alpine 3.22.7 ([6f077be](https://github.com/this-is-tobi/rta/commit/6f077be6eb07f76ff617ecc1481f41c6e7cdbc7a))

## [0.50.0](https://github.com/this-is-tobi/rta/compare/v0.49.1...v0.50.0) (2026-10-25)


### ⚠ BREAKING CHANGES

* **net:** `rta net send` asks at a terminal, and exits 3 where there is none unless it is given --yes. An environment's grant bundle issued with --safety write no longer takes in net.send; --safety destructive does.
* **http:** `rta http delete` asks at a terminal, and exits 3 where there is none unless it is given --yes, as `rta note rm` does. An environment's grant bundle issued with --safety write no longer takes in http.delete; --safety destructive does.

### Features

* a certificate, a path, a repository or a key refused names its input ([ef24883](https://github.com/this-is-tobi/rta/commit/ef248831db3e2c4cb59fd9d5744ca3e0ffdf753e))
* a note, a template, a package or a sort refused names its input ([4ad9acc](https://github.com/this-is-tobi/rta/commit/4ad9acca5791a578a9b83dbf154fcb0fe4431c14))
* **app:** offer the flag whose help names the word typed as a flag ([9266742](https://github.com/this-is-tobi/rta/commit/9266742f9e8aa0d21f21518dec0f474efdcde73a))
* **audit:** a host, a domain, a path or a product refused names its input ([c698eaf](https://github.com/this-is-tobi/rta/commit/c698eaf8718fa0cbfaeabe00b10043bb3ed486e2))
* **codec:** a value, a token or a key that does not decode names the input ([26a1100](https://github.com/this-is-tobi/rta/commit/26a1100370a3b301ea7940c6f5d8f19477b5f16e))
* **grant:** a grant, a lock or an answer refused over one input names it ([c53ef6b](https://github.com/this-is-tobi/rta/commit/c53ef6ba95f3b9990de3c4e4d4aa5a25295ed581))
* **kv:** the store's refusals of one input name it ([61a1d6a](https://github.com/this-is-tobi/rta/commit/61a1d6a60f03aaa1e82f4fcc156f2a17dd829e40))
* **net:** a host that does not exist, a bad port or a file refused names its input ([276fb95](https://github.com/this-is-tobi/rta/commit/276fb9520f88379e72a54030a829992d9875b549))
* the host's refusal of one input names it, to an agent and to a script ([bceca88](https://github.com/this-is-tobi/rta/commit/bceca881f38bcd3976145deb044f4b3d2b6449e7))
* **tui:** a refusal of one box opens the form that sent the call again, on that box ([d7d39ce](https://github.com/this-is-tobi/rta/commit/d7d39cea79880a192ec4636bbc5a29db10d5aea5))
* **tui:** esc on the second step of a two-step form goes back to the first ([88d2ef0](https://github.com/this-is-tobi/rta/commit/88d2ef073116e0669710ef89428c0e98d0e1fdd1))
* **view:** an error can name the input it is about ([3bd9b40](https://github.com/this-is-tobi/rta/commit/3bd9b406d16f793cd56713c1f7e723a1f8fb0583))


### Bug Fixes

* **app:** a mistyped command is never offered the command that does the reverse ([664a1a1](https://github.com/this-is-tobi/rta/commit/664a1a184ead568549f645324a69af6fe4c9e11b))
* **app:** answer `rta version` with the flag whatever the plugins' keywords say ([1d35d82](https://github.com/this-is-tobi/rta/commit/1d35d82a531fbecc2ec5f06f06c09ec5a464d2c7))
* **app:** never offer the other side of a switch for a mistyped flag ([fd6f734](https://github.com/this-is-tobi/rta/commit/fd6f7345e515f8e6d738eeb8c11dc03f1e09f65c))
* **codec:** a token part that does not decode says what a token is, not which byte failed ([0701a80](https://github.com/this-is-tobi/rta/commit/0701a8018aac6f5c681d0e6bf83b2090fb148077))
* **dashboard:** a preview says what the change would do, not what it would have done ([0a06525](https://github.com/this-is-tobi/rta/commit/0a06525b364d5cbc55508afc1bb8c6ee87c1bda0))
* **eol:** an empty listing says which filter found nothing ([5b28e0d](https://github.com/this-is-tobi/rta/commit/5b28e0d4d50bf03623fe9ea1ac2cbabde2983e0d))
* **git:** the walk out of the roots says it found no repository within them ([a8ad2e6](https://github.com/this-is-tobi/rta/commit/a8ad2e68f5b05f804fc1ef9c730a1758a2d642a5))
* **help:** list --dry-run on the reads that preview where a request or a file would go ([fc937c4](https://github.com/this-is-tobi/rta/commit/fc937c49d9331e31eedb1fa41a8027d8180f9b99))
* **http:** a DELETE is destructive, and a dry run reads no credential and looks up no host ([bd1303d](https://github.com/this-is-tobi/rta/commit/bd1303d804d03fd15869bb49474a23423280c37a))
* **http:** a header or a URL net/http will not send is refused before anything leaves ([2cec076](https://github.com/this-is-tobi/rta/commit/2cec076f2729fc5f1683e67c6f34bec376bd6dd7))
* **lock:** a verb in the name's place is refused as one even with a name after it ([3fe8fa8](https://github.com/this-is-tobi/rta/commit/3fe8fa82d6c51eed653e092d3e09fa545786ed2a))
* **net:** net.send is destructive, as the DELETE it can send already is ([9c3d335](https://github.com/this-is-tobi/rta/commit/9c3d3352d9bb6451dc1681dd0d1972f857f9fdc1))
* **pkg:** go's package is the name of a binary in GOBIN, never a path out of it ([67a3edd](https://github.com/this-is-tobi/rta/commit/67a3edd3e67b92014bba20cf0fa8cf2f1d28a23f))
* **plugin:** plugin trust given a path says it takes the name a plugin is installed under ([4356ee8](https://github.com/this-is-tobi/rta/commit/4356ee8aa76f42befb297de5278d2de258bf0d66))
* **sys:** an added cpu, disk or ps tile runs at the host's pace and promises no connection ([606b28c](https://github.com/this-is-tobi/rta/commit/606b28cdf1662e2e8058358d8487173155501991))
* **tui:** a change made from the dashboard runs the tiles of its plugin again ([64cf6d9](https://github.com/this-is-tobi/rta/commit/64cf6d9dba45a7492d3b4d3ca84b0dea77bb240d))
* **tui:** a passphrase the store refuses brings the unlock form back, not an error page ([6041679](https://github.com/this-is-tobi/rta/commit/60416797a83faef83f8a7abe8e52182aee45c8b3))
* **tui:** esc clears an add, copy or theme picker's filter before it closes the picker ([b6d794a](https://github.com/this-is-tobi/rta/commit/b6d794a2ccde3fd6f0ef99af506ce4b18cd1a83b))
* **tui:** r does not send a destructive call that succeeded again ([b2b92d6](https://github.com/this-is-tobi/rta/commit/b2b92d65b7295e17b040d1283693ca36faf2454d))
* **tui:** the theme editor asks before esc or ctrl+c throws its colours away ([80cc80f](https://github.com/this-is-tobi/rta/commit/80cc80f39f247cf21943cb9bac1b8b57e0a50d36))


### Dependencies

* **deps:** move to Go 1.26.10, which distrusts compromised intermediate certificates ([c563757](https://github.com/this-is-tobi/rta/commit/c563757433ecb06f4c34b0c5e10c1e98b9dd11bb))

## [0.49.1](https://github.com/this-is-tobi/rta/compare/v0.49.0...v0.49.1) (2026-10-20)


### Bug Fixes

* **plugin:** list a value once when a live press gets it from the service twice ([7772c7d](https://github.com/this-is-tobi/rta/commit/7772c7d8dc934cf71ae77d99da20dc004f24e53f))
* **tui:** an added tile takes the place of the tile it is, not of the last one of its key ([ef9ee7d](https://github.com/this-is-tobi/rta/commit/ef9ee7d2385b330271b0765e5afeb3bab7b575c4))
* **tui:** hold a live completion press to the profile's fence before it reads ([88b5207](https://github.com/this-is-tobi/rta/commit/88b5207c67b21f182a702f164cf45cdbc547e272))
* **tui:** offer the profile's own entries when a live press on a fenced box gets no answer ([9d17419](https://github.com/this-is-tobi/rta/commit/9d17419a608334bb425867d3bc627a168f070d59))

## [0.49.0](https://github.com/this-is-tobi/rta/compare/v0.48.0...v0.49.0) (2026-10-19)


### ⚠ BREAKING CHANGES

* **theme:** the built-in primary, accent and label colours change from orange, amber and slate blue to violet, azure and steel teal. Anyone who relied on the default look sees the new one; nobody who states a theme: block or a profile color: is affected. To keep the old look, set theme.primary to '#D97757', theme.accent to '#D77015' and theme.label to '#7794B6'.

### Bug Fixes

* **theme:** hints, help and docs offer a slot's own built-in colour as the example ([ef28159](https://github.com/this-is-tobi/rta/commit/ef281597c61ab60dcc41a778c880c19396e69a04))
* **theme:** the default primary is a violet, apart from every status colour ([3f24605](https://github.com/this-is-tobi/rta/commit/3f246057d2eed329746c9007acc8fc7a449a5471))

## [0.48.0](https://github.com/this-is-tobi/rta/compare/v0.47.0...v0.48.0) (2026-10-19)


### ⚠ BREAKING CHANGES

* **audit:** a script or an agent that branches on audit.kube.failed for an expired login or a failed credential plugin reads audit.kube.auth.failed or audit.kube.credential.missing instead.
* **fs:** a script or an agent that branches on fs.tree.denied, fs.hash.denied or fs.usage.denied reads the same code ending `.unreadable` instead.
* **tunnel:** a script or an agent that branches on the code tunnel.auth.denied reads tunnel.auth.failed instead.
* **tunnel:** a script or an agent that branches on the code tunnel.unauthenticated reads tunnel.auth.failed instead for a login the cluster did not accept, and tunnel.credential.missing for a credential plugin that failed.
* **audit:** a script or an agent that branches on the code audit.kube.forbidden reads audit.kube.denied instead. Nothing else about the answer changed.

### Features

* **app:** a list flag leaves out what an earlier occurrence of it gave ([1a29855](https://github.com/this-is-tobi/rta/commit/1a298555bd102931a1ed69ef5be6289ae52cd3c7))
* **audit:** a kubectl refusal of the account is audit.kube.denied ([b78b392](https://github.com/this-is-tobi/rta/commit/b78b392832c06416b207bb571589f95ec2f3b1b9))
* **audit:** an expired kube login is audit.kube.auth.failed ([ed872b4](https://github.com/this-is-tobi/rta/commit/ed872b4512ae3f1ce53003c41dff0ca984130fb3))
* **config:** theme.status on every surface that writes or reads the theme block ([562729b](https://github.com/this-is-tobi/rta/commit/562729bf5d0570a932bf7da927e0845b70fccda7))
* **plugin:** accept Live completion on a list input ([ad88ee9](https://github.com/this-is-tobi/rta/commit/ad88ee9874228995e5aaacccf8b165aab0cddee7))
* **sdktest:** note a code that words a refused credential another way ([3c8f139](https://github.com/this-is-tobi/rta/commit/3c8f139c12fadd708d9c8db01e6117980a249612))
* **theme:** a status setting that quiets the colours that grade ([41519b3](https://github.com/this-is-tobi/rta/commit/41519b3fca0f2c972d273100216732b0a840e6a4))
* **tui:** a status box in the theme editor ([d03c29b](https://github.com/this-is-tobi/rta/commit/d03c29b0143b1a4c2ca8d8c9ba37d4d8093dac85))
* **tui:** a tab on a live list asks the service for the element being typed ([c2955b6](https://github.com/this-is-tobi/rta/commit/c2955b661b857f67e6ded9ae7d20e5e83cf48adc))
* **tui:** draw the grades the dashboard builds itself by the status setting ([0953a0f](https://github.com/this-is-tobi/rta/commit/0953a0f4368d5f1467beaa99b6cc8944cbb350bb))
* **tunnel:** a login the cluster did not accept is tunnel.auth.failed ([4dc7a28](https://github.com/this-is-tobi/rta/commit/4dc7a2800cc86183db1cb99ae0009c86a53f4832))


### Bug Fixes

* **config:** name dashboard.width in the config help, not the key that is gone ([3ad3da1](https://github.com/this-is-tobi/rta/commit/3ad3da1fe4acca5e19e4253c9db6c10db7eb0f48))
* **fs:** a path the operating system refuses is unreadable, not denied ([2a05102](https://github.com/this-is-tobi/rta/commit/2a05102181d94d01bed0c5d00b7e7fda452d40b7))
* **tui:** a live completion resolves with the connection's fence, as the run does ([de9c331](https://github.com/this-is-tobi/rta/commit/de9c331c5f8c5a9a7831a0e9a207de23711444ea))
* **tunnel:** a key the bastion refused is tunnel.auth.failed too ([b131b3e](https://github.com/this-is-tobi/rta/commit/b131b3efa6c2701f2976a903b90fca45981ed8fd))

## [0.47.0](https://github.com/this-is-tobi/rta/compare/v0.46.0...v0.47.0) (2026-10-19)


### ⚠ BREAKING CHANGES

* **pkg:** `rta pkg overview` and `rta pkg os`, and the pairs a script reads from them, changed. There is a new first row "status", with "total behind" and "reboot" under it. A manager that is current has no row in the compact answer: read it from `--detail`, or count it in "managers N current". A manager that failed reads "could not be read — <why>" where it read "fail <why>", and a tool that could not be held against its release reads "could not be read" where it read "could not be checked". After a failed OS read "os updates" starts "unreadable — ", "reboot" is "unknown" and the "note" row is gone. And "tools" is absent from the compact answer while no tool is listed.
* **git:** `rta git overview` and the pairs a script reads from it have a new first row "status". "state" and "tracking" (when gone) and "working tree" (when unmerged) start with "warn — ", so a comparison with "merge in progress" or "origin/main (gone)" must expect the prefix; a branch with no upstream has a "tracking" row, "none — never pushed", where it had none; and an unreadable working tree starts "could not be read — " where it started "unreadable — ".
* **builtin:** `rta agent overview` and `rta kv overview`, and the pairs a script reads from them, have a new first row "status". In agent overview "needs your grant" moved up under "waiting on you" and a count above zero starts with "pending " ("pending 2 — kv.get db-password"); "locked", "roles in force" and "you approved live" are absent while they say nothing, so read them from `rta agent overview --detail` (the "activity" section) or treat a missing row as nothing/none/0; an unreadable row starts "could not be read — " where it started "unreadable — ". In kv overview an unreadable store answers with "status: fail — unreadable store" and exit 0 where it was the error kv.store.unreadable. The dashboard tile of either carries the shorter keys and values above.
* **time:** `rta time at` with no instant (or `now`), and the tool time_at called the same way, no longer print the "relative" and "epoch-ms" rows. Add `--detail` (the `detail` argument over MCP) to get them back, or name the instant: `rta time at now --detail`.
* **cert:** anyone reading the rows of `rta cert expiry` (or the tool cert_expiry) by position gets the time left in the second cell and the date in the third, where they were the other way round, and the rows in urgency order and not in the order of the hosts given. The verdict is still the fourth cell and the host the first, so a filter such as `select(.[3] != "ok")` keeps working; read the time left as `.[1]` and the date as `.[2]`, or match a row to its host by `.[0]`.
* **net:** anyone parsing the pairs of `rta net overview` (or the tool net_overview) loses the per-interface rows, the "proxy" row when no proxy is set, and the long throughput key, and gets "status", "route", "traffic", "hosts" and "ip". Read `numbers` for the figures, and `rta net overview --detail` for the interfaces, the IPv6 addresses and every resolver.
* **sys:** anyone parsing the pairs of `rta sys overview` (or the tool sys_overview) gets a new first pair, "status", and different values: "host" is last and holds the name and uptime only (the OS and architecture are in --detail), "mem" is led by a verdict word and the pressure instead of "used / total (percent)", and "disk", "load" and "swap" are reworded. Read the figures from `numbers` (`-o json | jq .numbers.disk_percent`) instead of the sentences.
* **pkg:** a tool listed under `plugins: pkg: tools:` whose binary answers only to a `version` subcommand (kubectl, argocd, istioctl, linkerd, helm) no longer shows its installed version in `pkg.tools` and `pkg.overview`; its Installed cell is "-" and its status is unknown. There is nothing to change in the configuration that brings the version back, because rta no longer runs that form: read it by hand (`kubectl version --client`), or take the entry off the list if an unknown row is noise.

### Features

* **builtin:** lead the agent and kv overviews with a verdict and keep the sentences off the tile ([7e4c8ba](https://github.com/this-is-tobi/rta/commit/7e4c8ba854d35997a14bc2c8f6c9e8c0aa880dcf))
* **cert:** list the most urgent certificate first and run its tile every ten minutes at most ([6f4aeba](https://github.com/this-is-tobi/rta/commit/6f4aebaabda2be129ad9ce8a97baaaf906f3e285))
* **format:** add Uptime for how long something has been up, and say sys's uptime with it ([7a4912c](https://github.com/this-is-tobi/rta/commit/7a4912c49bc09c8315a7e2ce820cd321cc924028))
* **git:** lead the git overview with a verdict and say what a push depends on ([cea7107](https://github.com/this-is-tobi/rta/commit/cea7107cc34fe8767c14b1551e70e51bb1177b85))
* **net:** lead the network overview with a verdict and the default route ([e4cb6b9](https://github.com/this-is-tobi/rta/commit/e4cb6b997f7f9f42cae40feddf3451bdc7ca151a))
* **pkg:** lead the pkg overview with a verdict, fold the current managers, ask them together ([527f4a9](https://github.com/this-is-tobi/rta/commit/527f4a9ffa2272e97281a83fea944673a61614a2))
* **plugin:** a list input is every value its fence allows when a call names none ([56e64d3](https://github.com/this-is-tobi/rta/commit/56e64d339d2537044de8ab6ba090ca354eb5d414))
* **sys:** lead the host overview with a verdict and grade what it shows ([4ae9a96](https://github.com/this-is-tobi/rta/commit/4ae9a965f1f349ff7af23773ce52fd9a2a34e9c1))
* **time:** keep a clock to utc, local and epoch and run its tile at the timer's tick ([98a9398](https://github.com/this-is-tobi/rta/commit/98a9398183eeb5bfb430aa4371a3434004e09581))
* **tui:** a tile says when its answer is from, and slow tiles are not run at launch ([2aa8b2a](https://github.com/this-is-tobi/rta/commit/2aa8b2a4b019397bfa6ab1f6985b507f13f5c596))


### Bug Fixes

* **builtin:** tiles of capabilities that reach out declare a pace floor ([ee453bf](https://github.com/this-is-tobi/rta/commit/ee453bf6ae98fd0bd2fef2c3b4270bad97dc1ed2))
* **gen:** an added overview tile rolls its secrets once a day, not every five seconds ([92585b6](https://github.com/this-is-tobi/rta/commit/92585b69275a50eca957c7aa7e5ec1dc5cb8dbe4))
* **net:** the overview's throughput leaves out the loopback and a container host's plumbing ([a6f2098](https://github.com/this-is-tobi/rta/commit/a6f20984119b5450464be2d3220f2c735da1c9e0))
* **pkg:** read a listed tool's version with --version alone, never with `<bin> version` ([26678fd](https://github.com/this-is-tobi/rta/commit/26678fde743c1abaa840a277c1bc2098bca8b73b))
* **pkg:** tools ask github.com once in ten minutes and stop at the first refusal ([0696fa1](https://github.com/this-is-tobi/rta/commit/0696fa189b5ece26bfab57434f217dcdb3e55534))
* **tui:** a graded column too wide for its tile is cut before it is dropped ([736d713](https://github.com/this-is-tobi/rta/commit/736d7139b56b501223bdde018019cc21f32b879c))
* **tui:** a tile whose credential is refused twice in a row stops asking until it is told to ([4800cd0](https://github.com/this-is-tobi/rta/commit/4800cd0112392e1bf2af9c88feedc4f63ea3ff41))
* **tui:** grade the words trouble is told in and draw a tile's border by its grade ([9bb7eb4](https://github.com/this-is-tobi/rta/commit/9bb7eb4c2775de4dc49443c83df53d2de1d504bb))

## [0.46.0](https://github.com/this-is-tobi/rta/compare/v0.45.0...v0.46.0) (2026-10-18)


### ⚠ BREAKING CHANGES

* **view:** a script that read `rta profile show -o json|yaml|csv|md` for a key with leading spaces (`  set:timeout`, `  credential:password`) now meets the key without them. One that read `rta fs tree -o json|yaml|csv|md`, or an agent that read fs_tree, and counted or skipped the child labelled "…" now finds no such child: the cut is in `warnings`, entries coded core.tree.cut. Match the key without its indent, drop the code that skipped "…" entries, and read `warnings` where a tree must say it was partial. A file named "…" is now listed in quotes.

### Features

* **builtin:** declare the group of an input where the fallback would miss it or get it wrong ([20fc721](https://github.com/this-is-tobi/rta/commit/20fc721c3d6d355f7c35be6c182265b21f1d6939))
* **plugin:** an input can name the block of a form it is shown in ([98ec1f9](https://github.com/this-is-tobi/rta/commit/98ec1f9803efa051d68a705536fe0275cbbfa00d))
* **tui:** a run form asks the call's own inputs first and the connection under a heading ([d4ab4fc](https://github.com/this-is-tobi/rta/commit/d4ab4fc331baf66efd43a9214c138d364feb708d))
* **tui:** a run form draws its inputs in named blocks, one row each ([ddce3ed](https://github.com/this-is-tobi/rta/commit/ddce3ed1017fc58fc8264ae12294e2f2e9a836c6))


### Bug Fixes

* **pkg:** tools read their latest tag from github.com, not from the rate-limited API ([bbfa9ed](https://github.com/this-is-tobi/rta/commit/bbfa9ed89db46c6622d80f88731796b132b29629))
* **plugin:** note an agent-offered secret and an input without help; send no view as an empty text ([45e8a12](https://github.com/this-is-tobi/rta/commit/45e8a1237bfe9639dce7f08c3057ae7b935721a4))
* **tui:** a long result shows how far down it is, ends on home and end, and teaches paging ([c97aeb3](https://github.com/this-is-tobi/rta/commit/c97aeb34b26d0a21eee678e73f7b5914f3349935))
* **tui:** choose the ad hoc entry with enter, not by passing the cursor over it ([3c75401](https://github.com/this-is-tobi/rta/commit/3c75401bea7bcd21528c4736ad17b447b3eadfec))
* **tui:** esc and ctrl+c ask before they discard a form where something was typed ([3b3f52c](https://github.com/this-is-tobi/rta/commit/3b3f52ca412234d5efb4508ff424c14545df8b8c))
* **tui:** list only the environment that is on in a run form's picker ([fbf4c10](https://github.com/this-is-tobi/rta/commit/fbf4c100fb87fe84ff51b0e0a352d67f6f7ece59))
* **tui:** the catalogue says the selected row in full on a line above the bar ([06ac143](https://github.com/this-is-tobi/rta/commit/06ac143010474a9605a3247b7e4745c969127a67))
* **tui:** the first key typed in a box that shows a default replaces it ([84d7e80](https://github.com/this-is-tobi/rta/commit/84d7e80bf3fd968bfcae0b27fd0f7e6b80ff4f7e))
* **view:** leave a key's layout and a cut tree's last line out of the formats a program reads ([70c9ab6](https://github.com/this-is-tobi/rta/commit/70c9ab65d30c40d2bf7c694c4c0166317b31a9ff))

## [0.45.0](https://github.com/this-is-tobi/rta/compare/v0.44.1...v0.45.0) (2026-10-18)


### ⚠ BREAKING CHANGES

* **builtin:** take every timeout and wait as a duration with its unit, not as seconds
* **cert:** cert expiry exits 1 after its table when a host could not be checked
* **agent:** give the full log one fixed set of columns and the record's own instant
* **passkey:** `rta grant guard on`, `rta operator init` and the first write to a new kv store now refuse a passphrase under eight characters. Existing guards, operator keys and stores with a shorter one keep opening.
* **policy:** `rta policy init --force` over a file that is not the starter now asks at a terminal and refuses without one unless --yes is given, and refuses outright when the starter would loosen the ceiling in the file.
* **audit:** an agent that called audit_kube_eol, audit_kube_netpol, audit_kube_podsecurity, audit_kube_quotas or audit_kube_rbac with no grant is now refused with core.grant.required. `rta grant allow audit.kube.rbac --agent <name>` allows one for the whole cluster, and naming a namespace after the capability narrows it to that namespace.

### Features

* **tui:** a form's head says what class of call it is and where the cursor is ([d59a8f7](https://github.com/this-is-tobi/rta/commit/d59a8f79fff24769768398c164fa1d31b145d847))
* **tui:** an empty box shows the first example its capability declares ([1cb3c3e](https://github.com/this-is-tobi/rta/commit/1cb3c3ecaf6806ce06718a752d16bae22aefcc82))


### Bug Fixes

* **agent:** give the full log one fixed set of columns and the record's own instant ([f1cc8cf](https://github.com/this-is-tobi/rta/commit/f1cc8cf71c37990bdf8d2cbecf1585c73ffd88f8))
* **agent:** the allow card shows every argument, and a remote allow shows the call it signs ([f91f2cc](https://github.com/this-is-tobi/rta/commit/f91f2ccea0315a927fed7922bb453340a718bc1c))
* **app:** ^C at a prompt ends the command at once and says it was cancelled ([f7b446f](https://github.com/this-is-tobi/rta/commit/f7b446f7f093368731c55a57ced07dab7c865c9f))
* **audit:** clip a finding to a line only where a person is scanning a screen ([70d4909](https://github.com/this-is-tobi/rta/commit/70d49096c4cf386b407f9285fccc71caff9d15aa))
* **audit:** grade every spelling of an unrestricted shell, not only the bare rule ([92f7e12](https://github.com/this-is-tobi/rta/commit/92f7e123767eb6e221643a7b188ca531b667d480))
* **audit:** the five kube audits cost a grant, narrowed to a namespace ([17496b9](https://github.com/this-is-tobi/rta/commit/17496b9f7436b3b98a90c459c64b24245799a089))
* **builtin:** take every timeout and wait as a duration with its unit, not as seconds ([5484c09](https://github.com/this-is-tobi/rta/commit/5484c09a8ae6a73f2b0f6c3e6987ace77ab33f97))
* **cert:** cert expiry exits 1 after its table when a host could not be checked ([64064f9](https://github.com/this-is-tobi/rta/commit/64064f9d5e8a09624a4e41a9dbbff90d29a670d7))
* **cli:** answer --json, now and ls with what they mean ([464ea1d](https://github.com/this-is-tobi/rta/commit/464ea1d2bde7c8eca190c904264b5526de83eee9))
* **grant:** a refusal's command keeps what the agent chose out of its flags and its shell ([2c0cd7c](https://github.com/this-is-tobi/rta/commit/2c0cd7c8cf601f53dced8af6b4ce7876f3b643ac))
* **grant:** say how far a role line or a remote grant reaches, as grant allow does ([78cbb20](https://github.com/this-is-tobi/rta/commit/78cbb20fcc824f5139476f49cd853527613427cc))
* **help:** one usage line, a switch drawn bare, and the groups described ([3d79065](https://github.com/this-is-tobi/rta/commit/3d790658ab3131a6bf6666c181db0e99327f5b8c))
* **http:** a piped body is the one fetched, and --dry-run sends nothing for a get or a head ([6d7df15](https://github.com/this-is-tobi/rta/commit/6d7df15fbc70eb78a54098012cb2fbfec6f7acf7))
* **keys:** ask for a new key's passphrase at a terminal rather than writing it bare ([8d60fe3](https://github.com/this-is-tobi/rta/commit/8d60fe3b8f837b23d0ad43f0e2e732ddedd929d2))
* **kv:** name what moving to a key file costs, and stop suggesting the flag ([a7251ed](https://github.com/this-is-tobi/rta/commit/a7251ed2e2af3acc369f6183a609db61db333504))
* **kv:** say that a value given after the key is in the history, and offer the pipe first ([b27acd0](https://github.com/this-is-tobi/rta/commit/b27acd0468d271e652f8ade9b59e0e39d1296e6a))
* **mcp:** a cut or too-large result names the called tool's own levers ([47c4055](https://github.com/this-is-tobi/rta/commit/47c4055ea79a9aec2fa71b6c1ac056474d38af01))
* **mcp:** a profile written under a running server reaches the tool list the client holds ([03cc9fa](https://github.com/this-is-tobi/rta/commit/03cc9fa22f246f9de951cd59e7f3e15f0e9c5883))
* **mcp:** an error handed to an agent names the connection the operator stated by its profile ([d0a009f](https://github.com/this-is-tobi/rta/commit/d0a009f6b2eb869fe40d142eac264a69a734c65e))
* **mcp:** the arguments a call is approved and logged with are the ones it runs with ([a47da39](https://github.com/this-is-tobi/rta/commit/a47da3950af85bcc31a42208a12e9274ad115c52))
* **passkey:** a new passphrase needs at least eight characters, counted as runes ([22e5c0b](https://github.com/this-is-tobi/rta/commit/22e5c0ba36772c1ef989b83266320757d4d0fd4a))
* **paths:** say once that a directory rta cannot write is not a lock problem ([55a1366](https://github.com/this-is-tobi/rta/commit/55a1366fd805832863bb3d3e1c26079d64713522))
* **plugin:** index add says a plain directory is not a repository and an uncommitted one is empty ([10d1d52](https://github.com/this-is-tobi/rta/commit/10d1d522aa7ecc8d72df6c72a063c73835bf4f29))
* **policy:** policy init --force never writes a ceiling looser than the one that stands ([e8f8fa6](https://github.com/this-is-tobi/rta/commit/e8f8fa6cfe0fb98c8f534482ab5f71d4a70e5506))
* **sdktest:** name go test -v where the notes are, and stop advising dump, query and destroy ([39712ba](https://github.com/this-is-tobi/rta/commit/39712babca634ad4d984ae5f8f19660c3ab427f5))
* **textclean:** a record naming a host that is not ASCII shows the host's xn-- name beside it ([0eb2f53](https://github.com/this-is-tobi/rta/commit/0eb2f53116daad13271344887ec22b263018966e))
* **tui:** --no-color reaches the TUI as the colour profile NO_COLOR gives ([b14ec57](https://github.com/this-is-tobi/rta/commit/b14ec57a8440c5781b76bcb7b81559386a0962c8))
* **tui:** a form marks a required box on its title and drops Go's type names ([84457bf](https://github.com/this-is-tobi/rta/commit/84457bfe7dfbf50441696ed12a9360a948e11a80))
* **tui:** a form's refusal is wrapped across the footer and keeps its remedy ([b0a8ed3](https://github.com/this-is-tobi/rta/commit/b0a8ed34dab78c20fa4824ad07e761544949c1d5))
* **tui:** a save the file refused and a key with nothing to do are flashed with the cross ([edc075d](https://github.com/this-is-tobi/rta/commit/edc075d6e0fc455d5b89013e93dab74a412fb005))
* **tui:** an empty search box suggests what to type ([7855d98](https://github.com/this-is-tobi/rta/commit/7855d9867b886b4d923d02d0252f519030d157e0))
* **tui:** denying a parked call leaves a receipt that names it ([1e7b12f](https://github.com/this-is-tobi/rta/commit/1e7b12f1427ef463ab0472b11f7909b34d39615e))
* **tui:** end and a shrunk window keep the selected tile in the rows the dashboard draws ([9cdd268](https://github.com/this-is-tobi/rta/commit/9cdd268c440ef5b17f224b3ee05e226f023ea172))
* **tui:** esc clears a picker's filter before it cancels the form ([80926ae](https://github.com/this-is-tobi/rta/commit/80926ae9fd410a5a7c99e6e1ee53a03680a5e53f))
* **tui:** esc on the form e opened goes back to the result it came from ([39dcb52](https://github.com/this-is-tobi/rta/commit/39dcb52f57e071d08f59a81014a7ebd58b185ca5))
* **tui:** the catalogue names its applied filter, labels esc truthfully and teaches its paging keys ([333ecd4](https://github.com/this-is-tobi/rta/commit/333ecd4c64767db72c6e1e0ac83559c3a85a4a33))
* **tui:** the footer names the key that reaches the environment picker ([b2a26be](https://github.com/this-is-tobi/rta/commit/b2a26be40be8b8415201996c9fc530e96ba6fce6))
* **tui:** the key overlay takes two columns on a short terminal and the dialog keeps off its bar ([09fc4a1](https://github.com/this-is-tobi/rta/commit/09fc4a1a93f057e26db9edfd77c0befcaed6b501))
* **tui:** the plugin allow form names the file each box lets a plugin read ([b20bb8c](https://github.com/this-is-tobi/rta/commit/b20bb8cf76b5539183c80a7e93bfffa77ef6c740))
* **tui:** the plugins and profiles panes draw information in the muted colour, not the border's ([d0fa199](https://github.com/this-is-tobi/rta/commit/d0fa1990ff0f5a3983d025f5ae5fdec89c7bc9e3))
* **tui:** the second stage of a form names the record the first chose ([b7aaf59](https://github.com/this-is-tobi/rta/commit/b7aaf59eab09d8376d62a1f20fb803f7c1d57a82))
* **tui:** the wheel brings the selection to the nearest row the dashboard still draws ([e87fa74](https://github.com/this-is-tobi/rta/commit/e87fa74e2a6ddf14cd30231111c9b265f09c89f3))
* **view:** leave a column's priority and a core's float noise out of what an agent reads ([8d92874](https://github.com/this-is-tobi/rta/commit/8d928747b2f75163e228c2b2363fdb87080fe065))

## [0.44.1](https://github.com/this-is-tobi/rta/compare/v0.44.0...v0.44.1) (2026-10-17)


### Bug Fixes

* **tui:** v walks the views the other way round from V, instead of toggling to the last one ([8cefda2](https://github.com/this-is-tobi/rta/commit/8cefda25d167b43db46f8d8e0e6bab1ac46842d4))

## [0.44.0](https://github.com/this-is-tobi/rta/compare/v0.43.0...v0.44.0) (2026-10-17)


### ⚠ BREAKING CHANGES

* **config:** a profile links the dashboard views of its environment, as a name or a list
* **tui:** the search starts on / or enter, and a letter on the search line is a command

### Features

* **audit:** kube eol maps an image to its product from a built-in table and the images setting ([0bd506b](https://github.com/this-is-tobi/rta/commit/0bd506bb6123c7742ea305f56e14d1fbb4a6642b))
* **config:** a profile links the dashboard views of its environment, as a name or a list ([84be843](https://github.com/this-is-tobi/rta/commit/84be843620d21acfe0a195f45efca2ef5727a02f))
* **findings:** a row can stand for several checks, and a page can carry a table of its own ([ca1f913](https://github.com/this-is-tobi/rta/commit/ca1f913a833ca7b65c7fe90ed77be863649ab111))
* **tui:** locking the store asks first, in a dialog over the dimmed screen ([2817741](https://github.com/this-is-tobi/rta/commit/28177416a9e5064d8cc3e0e207f327af0cd89123))
* **tui:** the search starts on / or enter, and a letter on the search line is a command ([4e25406](https://github.com/this-is-tobi/rta/commit/4e25406b3c199e56330c7ecfa57ab71fb33987e9))
* **tui:** the V key walks the screens its environment links, and v goes back to the last one ([6a33691](https://github.com/this-is-tobi/rta/commit/6a33691c62fe54c466f72910a4aa4da7cc82af99))
* **view:** a table column can say how willingly a narrow screen gives it up ([37d839a](https://github.com/this-is-tobi/rta/commit/37d839a226ee7a6aa329f625826d500874e95432))


### Bug Fixes

* **audit:** a kube audit tile is re-run every ten minutes, and the eol one every two hours ([2049cd0](https://github.com/this-is-tobi/rta/commit/2049cd036eb358afed0191d23c9da98b6d3b3d2f))
* **audit:** a kube audit's detail page lists each finding once ([425adb3](https://github.com/this-is-tobi/rta/commit/425adb3322dc949493435f3a39a45172f662d809))
* **audit:** a name the cluster supplies is listed, not put raw into a kube finding ([d5761f0](https://github.com/this-is-tobi/rta/commit/d5761f0a436b1ec05400caa61ab7f8f709c628ca))
* **audit:** kube eol counts every image it did not grade, and lists each with a reason ([07b462f](https://github.com/this-is-tobi/rta/commit/07b462f59c99af396e55a84be14b9e870d6ac863))
* **audit:** kube rbac says RoleBindings are not read, and a slow list is not an unreachable cluster ([88d894d](https://github.com/this-is-tobi/rta/commit/88d894d440dbc7c4a810c186b71058cbb1efd2b9))
* **audit:** kube rbac's description says which bindings grade fail, and system:masters is not one ([67aaa0e](https://github.com/this-is-tobi/rta/commit/67aaa0e9d9080db6405f03cb39392bb89671af98))
* **audit:** one product endoflife.date does not answer for no longer sinks a kube eol report ([81687f6](https://github.com/this-is-tobi/rta/commit/81687f65112b7d7283ee72e3085c73dd13f5ff2a))
* **audit:** the image table knows csi-node-driver-registrar, listed under a longer name ([d936888](https://github.com/this-is-tobi/rta/commit/d9368888e600f28a62e12fa59749afbc8e2e790d))
* **cli:** a list flag completes the element after the comma ([3abeda5](https://github.com/this-is-tobi/rta/commit/3abeda5161b809e53159ecd8dba33cb05aa5dfbb))
* **completion:** a candidate is offered once, and a hostname on two lines is one name ([281887f](https://github.com/this-is-tobi/rta/commit/281887fccbe5aff8de58ccf65c4ae8eebc84451f))
* **completion:** a list of what exists is not padded with what was used ([e30a7eb](https://github.com/this-is-tobi/rta/commit/e30a7ebc91bc55ea392ec42b028f00538c37b65a))
* **findings:** a page section is sent whole to a model, as the compact table is ([ef35f49](https://github.com/this-is-tobi/rta/commit/ef35f49a693d0423dfe9bc220ca14348360f823c))
* **kv:** key boxes complete while the store is unlocked in the TUI ([f81e74b](https://github.com/this-is-tobi/rta/commit/f81e74be86474cd56a02de10dd3a613c5d37725e))
* **theme:** a sealed vault is red on its tile, and unreadable and not initialized are amber ([93a65e5](https://github.com/this-is-tobi/rta/commit/93a65e554a34edcce9d7c3e7da293b0562dbbf8e))
* **tui:** the arrows walk a list box one item at a time ([0808fc0](https://github.com/this-is-tobi/rta/commit/0808fc0207b86121937fe8759256a4746616be61))

## [0.43.0](https://github.com/this-is-tobi/rta/compare/v0.42.0...v0.43.0) (2026-10-16)


### ⚠ BREAKING CHANGES

* **dashboard:** the grid is twelve tracks wide, and a tile has a width and a height

### Features

* **config:** a length of time is written one way, days included, everywhere ([303895a](https://github.com/this-is-tobi/rta/commit/303895a11334f5d4b357583863d36a21c098bbe9))
* **dashboard:** a tile that reaches a connection runs every 30 seconds, and never twice at once ([4b4011b](https://github.com/this-is-tobi/rta/commit/4b4011bd56b08ab0e3068b06be7285016079dbbc))
* **dashboard:** refresh states a tile's pace the same way on a tile, a section and the screen ([df9a96a](https://github.com/this-is-tobi/rta/commit/df9a96a9415ee9f7046024e6aa0e2877db78d44b))
* **dashboard:** the grid is twelve tracks wide, and a tile has a width and a height ([4db44a6](https://github.com/this-is-tobi/rta/commit/4db44a6502729660cbe9084cd1ac03776a50b1d1))


### Bug Fixes

* **theme:** a name that begins like a status word is not drawn as one ([5217138](https://github.com/this-is-tobi/rta/commit/5217138bbbe409a6e10ec5f8b500583bd01ec2fd))

## [0.42.0](https://github.com/this-is-tobi/rta/compare/v0.41.0...v0.42.0) (2026-10-16)


### Features

* **cli:** --profile completion follows the environment that is on ([fa1cad6](https://github.com/this-is-tobi/rta/commit/fa1cad67a0c742cf4fb3480783e04899002d5a35))
* **cli:** a read that names an environment and no target runs on every target it holds ([6de3307](https://github.com/this-is-tobi/rta/commit/6de33070175266d802c8321c30ecbb17ba1c52ea))
* **kv:** an unlock the person asks for, held in memory for the length they choose ([c37e404](https://github.com/this-is-tobi/rta/commit/c37e4049f93b2b05fa87d231c95fb9a1411e1e2e))
* **tui:** the U key unlocks the store for the session, and locks it again ([c613487](https://github.com/this-is-tobi/rta/commit/c613487d5de3abf7c5ebf801502e397eab665a50))


### Bug Fixes

* **kv:** the overview tells the TUI's reader to press U to unlock the store ([12639a6](https://github.com/this-is-tobi/rta/commit/12639a63d140767bc12160df0d15fe053f54da03))

## [0.41.0](https://github.com/this-is-tobi/rta/compare/v0.40.0...v0.41.0) (2026-10-15)


### ⚠ BREAKING CHANGES

* **explain:** a capability's inputs are a table beside its card

### Features

* **explain:** a capability's inputs are a table beside its card ([23baf2e](https://github.com/this-is-tobi/rta/commit/23baf2e42e1a7c9db60f7c602eb42ab1d2fafaa4))
* **gitignore:** list github/gitignore's templates and print several as one file ([0e1f184](https://github.com/this-is-tobi/rta/commit/0e1f18463972ade6a3e91029ce6f1a3e932c1a35))
* **grant:** warn when a grant hands an agent a credential a profile keeps ([15298c9](https://github.com/this-is-tobi/rta/commit/15298c9d1dba5d088fcc0323f9252fe65d0396cb))
* **mcp:** answer a misspelt tool name with the nearest one on offer ([41718ef](https://github.com/this-is-tobi/rta/commit/41718eff7eb82cf4979ea6247fab4a0c5a2e1a34))
* **sdktest:** note a Read that returns a credential and a tool no agent can call ([80cb293](https://github.com/this-is-tobi/rta/commit/80cb293213ec7259c26063b727c1a749ec024352))
* **sdktest:** note an Idempotent claim on an act that does more each time ([01874a9](https://github.com/this-is-tobi/rta/commit/01874a9a17289b6886049f194b88a31cad2ac96d))
* **tui:** home and end select the first and the last tile ([522e6b6](https://github.com/this-is-tobi/rta/commit/522e6b6fb169810ae9c0e950cf8af96bf5a58870))
* **tui:** shift+tab selects the tile before, as tab selects the next ([7ecdc22](https://github.com/this-is-tobi/rta/commit/7ecdc22bce34daa71926aafb6f3e5c601103b674))
* **tui:** the search box shows as many matches as the terminal has room for ([2866c2a](https://github.com/this-is-tobi/rta/commit/2866c2ab073e8fa654ca8c286c7812e577f5ec9f))


### Bug Fixes

* **agent:** the log and overview say where a refused connection's reason is ([7dcb6e6](https://github.com/this-is-tobi/rta/commit/7dcb6e624916dd5299fd3b546a263575c062304a))
* **app:** a value the declaration refuses exits 2 like one the parser refuses ([733aa3b](https://github.com/this-is-tobi/rta/commit/733aa3bfe1ea6735ac0c320ee9e2dcac6a3fac0e))
* **app:** the three ways a command line gets TLS wrong are answered about TLS ([506f6a5](https://github.com/this-is-tobi/rta/commit/506f6a5d46821ca3ba4d0acccad64834b47e6200))
* **doctor:** a profile's store credential is graded against the store ([0b66d36](https://github.com/this-is-tobi/rta/commit/0b66d36f2c542209220aacb9451e2fe9fd310a95))
* **git:** a log cut at its limit says the history continues ([5d1c3ea](https://github.com/this-is-tobi/rta/commit/5d1c3eaccb963f5eef91f33c31ba824c3d2f537f))
* **grant:** a revoke naming nothing that exists is refused, not reported as no grant ([b36b6a2](https://github.com/this-is-tobi/rta/commit/b36b6a27ce7db1060b6daa259d0b475eb1fbfebd))
* **grant:** say on the roster what a whole-plugin grant reaches ([639b2f5](https://github.com/this-is-tobi/rta/commit/639b2f5ed972edcc287671c17db7bc00e8389785))
* **grant:** say that a call failing inside the capability still spends its use ([2cf50b3](https://github.com/this-is-tobi/rta/commit/2cf50b39254dc006d330cad4f807da89769cd7fc))
* **grant:** say when the switched-on environment is why a covered call is refused ([668228d](https://github.com/this-is-tobi/rta/commit/668228d4d4b192ddc2ed4d075bc33055b3b35130))
* **kv:** a profile's own credential refusal says what to run, not whom to ask ([a9789d7](https://github.com/this-is-tobi/rta/commit/a9789d7ef59d481d5db748fb36b9121cf9f9f6de))
* **kv:** a store made with a generated key says where its key is looked for ([ecc8382](https://github.com/this-is-tobi/rta/commit/ecc83826558bbc7ad7b91bd4a10d621dc83925bc))
* **mcp:** a call that names no environment is still asked about while one is on ([0c5bc77](https://github.com/this-is-tobi/rta/commit/0c5bc770e9ca6ceb6adf46ba3e9994afdc690980))
* **mcp:** a refused credential or tunnel sends the operator to the record ([1a0fd64](https://github.com/this-is-tobi/rta/commit/1a0fd64ee4b589f3f29c6052ca811133d5c74d26))
* **mcp:** frame only the descriptions a plugin wrote ([14886d9](https://github.com/this-is-tobi/rta/commit/14886d9a18498b80aeb5124153b1c3ff2bf184b7))
* **mcp:** list profile as required wherever the schema publishes it ([434c194](https://github.com/this-is-tobi/rta/commit/434c1941010db8c4ffb04106d0b9036ada77071c))
* **mcp:** refuse a profile argument where the tool has no connection ([4e791eb](https://github.com/this-is-tobi/rta/commit/4e791eb070b6cccd03810edd9f4b093f92dbc565))
* **plugin:** dev runs its directory in place of an installed copy ([cdb1b75](https://github.com/this-is-tobi/rta/commit/cdb1b753cef00283298e915d4917396a6e083a7b))
* **plugindist:** the approval sentence leads with the command ([72428cd](https://github.com/this-is-tobi/rta/commit/72428cd32e9e6e11413e8ce6fd59d8d181983de6))
* **plugin:** install says the artifact is approved to run, and a dry run what it would ([5973612](https://github.com/this-is-tobi/rta/commit/597361218eab6c598159ca92b5da8b820ffe8750))
* **plugin:** list says where each plugin came from, once any is not built in ([acc8c32](https://github.com/this-is-tobi/rta/commit/acc8c32962c923a0ac9e22c0016ca572827c0357))
* **plugin:** the dev report says how the dashboard tile was chosen ([4ed0338](https://github.com/this-is-tobi/rta/commit/4ed03383fb20bcef57120a378894c9eab8af6b28))
* **plugin:** the install line says which of the claimed grants are for a person ([ba23a69](https://github.com/this-is-tobi/rta/commit/ba23a690318bc2820102b2f3b6f2949a3bf317fb))
* **plugin:** the scaffold's gitignore no longer hides a package of its name ([0e3fff3](https://github.com/this-is-tobi/rta/commit/0e3fff336428b6dec1c7fe2693a55698a1ac8654))
* **plugin:** the scaffold's suite drives its capability and ships no TODO text ([f25cfa6](https://github.com/this-is-tobi/rta/commit/f25cfa6391c80f7cbad3df0fb53361fe4cfb9d81))
* **plugin:** trust names the directory a built plugin sits in when it is off PATH ([4c4f063](https://github.com/this-is-tobi/rta/commit/4c4f06305a9dffccdfabb3f0f05314c0a0c6f0d1))
* **plugin:** trust no longer promises a load it cannot check ([900f3f9](https://github.com/this-is-tobi/rta/commit/900f3f9476a7c097e379edf41279761296b721da))
* **profile:** list, show and the TUI pane say when a credential reads a store nobody made ([fd0d215](https://github.com/this-is-tobi/rta/commit/fd0d2157567409e9ea2dde8b877ca5d92279584d))
* **render:** a table with a multi-line cell draws a rule between its rows ([18e560e](https://github.com/this-is-tobi/rta/commit/18e560e4131232c413347226f26de330a9d890cd))
* **tables:** the operator's tables name their columns in Title Case ([c2aa040](https://github.com/this-is-tobi/rta/commit/c2aa0405c06ed7b424297a83ce234e40cc691484))
* **tui:** a terminal too small for any tile says so and keeps the hint whole ([51094dc](https://github.com/this-is-tobi/rta/commit/51094dc671df9fecd2bc895d5db4dda05efd464c))
* **tui:** an empty tile that names its own key says to select it first ([51b16ec](https://github.com/this-is-tobi/rta/commit/51b16ec84a9f8450804d8983612d74476f666dcd))
* **tui:** name whom the lock form locks, and who was locked when it is done ([5e1eb9a](https://github.com/this-is-tobi/rta/commit/5e1eb9a5d2fcf4103916d2a234c6368926b91eb3))
* **tui:** search answers installed-but-stopped plugins and the plugin and profile panes ([c830331](https://github.com/this-is-tobi/rta/commit/c83033165accf3a5e63586c7bed4cac1db4a7a42))
* **tui:** the chosen answer of a yes/no box is bracketed without colour ([37bc99d](https://github.com/this-is-tobi/rta/commit/37bc99db8f57ad1f2f8d894e0e797ab4f97ee963))
* **tui:** the connection editor refuses a plugin that is not registered ([641aef2](https://github.com/this-is-tobi/rta/commit/641aef2547db430f6f387cb7881d20c589722731))
* **tui:** the form's footer names enter for what it does on the last field ([7d8e15e](https://github.com/this-is-tobi/rta/commit/7d8e15e2b260c478c2ea751a6cc0ff173f2830df))
* **tui:** the profile pane test reads the reason where the pane draws it ([c1571c1](https://github.com/this-is-tobi/rta/commit/c1571c114a74a4a0a224aaffc18e96be94f7a243))
* **tui:** the profiles panes show the reason for warn whole ([c2d5279](https://github.com/this-is-tobi/rta/commit/c2d527982614bf2526a1159b397e8c7c456df5f3))
* **tui:** the view key with nothing to show is drawn as guidance or a refusal ([8a15d06](https://github.com/this-is-tobi/rta/commit/8a15d06b77725fc75094830c5a3fa246e567501c))


### Dependencies

* **make:** hard has two halves a pipeline can run on two machines ([9cc3714](https://github.com/this-is-tobi/rta/commit/9cc371416e962991e54db5cdcd83cd229b535610))

## [0.40.0](https://github.com/this-is-tobi/rta/compare/v0.39.0...v0.40.0) (2026-10-14)


### ⚠ BREAKING CHANGES

* **kv:** kv status has no --detail, and kv_status no longer takes a detail argument; kv overview --detail is the page, with the folders and the readers.

### Features

* **cli:** draw in the colours of the environment a call is about ([16ff689](https://github.com/this-is-tobi/rta/commit/16ff689cb6ad12513ef008f75e4b8dc80d9a5bb0))
* **config:** a profile takes a theme block ([fa1674f](https://github.com/this-is-tobi/rta/commit/fa1674fcf76cbb8e90b400af061ece785126df5a))
* **config:** a profile's dashboard is the name of a view or a block of its own ([9d2459c](https://github.com/this-is-tobi/rta/commit/9d2459c618bd779e0b1a08e4eb17daf78e11ee36))
* **config:** check and doctor name a section that states nothing and a column count below zero ([777a651](https://github.com/this-is-tobi/rta/commit/777a651a22ac52f80bec79245c2b74798233135a))
* **config:** doctor and check say a screen that cannot be drawn, across files ([93577f5](https://github.com/this-is-tobi/rta/commit/93577f593b3361b216aeccd4d274c225cd9e2785))
* **config:** tiles name a section and a dashboard states how its sections start ([51a7642](https://github.com/this-is-tobi/rta/commit/51a76427293a13d6671848149acae6a396a03f7a))
* **dashboard:** a profile's own screen is the view named after the profile ([336c853](https://github.com/this-is-tobi/rta/commit/336c853b8704b4f4d283b0a413e88317f5259085))
* **dashboard:** add takes --section, list shows it, and sections lists every section ([bcee814](https://github.com/this-is-tobi/rta/commit/bcee81447f6475930c954fabac4a822949446f19))
* **dashboard:** add, hide and rm write a profile's own screen into its entry ([817f02d](https://github.com/this-is-tobi/rta/commit/817f02d46bf933e08b4291e33241b10fb7e97c37))
* **kv:** kv.overview hands a program its numbers ([baf3c0b](https://github.com/this-is-tobi/rta/commit/baf3c0be34c68d437b710df88214209826ba638b))
* **kv:** kv.overview leads with the count, then the lock, then the file ([31dd17b](https://github.com/this-is-tobi/rta/commit/31dd17b8f7ddd6cb960db5426ca5ad7f6699de34))
* **kv:** kv.overview shows what the store holds and how it is locked ([dbfbd8c](https://github.com/this-is-tobi/rta/commit/dbfbd8c89f17c3a5a07be4977ead8b7b53632ab2))
* **kv:** search words for kv.overview, and its gate held to kv.list's ([14a5a04](https://github.com/this-is-tobi/rta/commit/14a5a04c0c59a1335b0e7b42d20196a64dd495c6))
* **kv:** the dashboard's kv tile is kv.overview, and kv.status loses --detail ([e013fd7](https://github.com/this-is-tobi/rta/commit/e013fd78f9c16d0b2287dee4e4b1a231b18808b9))
* **profile:** list, show and rm say what screen an environment shows ([d8ccfd2](https://github.com/this-is-tobi/rta/commit/d8ccfd23b7b0fb9cbcfbb156318cd68174476136))
* **profile:** state, show and check a profile's theme from the command line ([f34bcea](https://github.com/this-is-tobi/rta/commit/f34bceaba4e386e7c909c51c6706a03872d33072))
* **theme:** fold an environment's colours over the operator's palette ([46f9d1c](https://github.com/this-is-tobi/rta/commit/46f9d1cee52c5619fa606a9983a61e60475a9787))
* **tui:** a form is drawn in the palette that is in force ([1c7a399](https://github.com/this-is-tobi/rta/commit/1c7a39901dd410042bf0979f646bdd99e7cd68ac))
* **tui:** a section's header counts a key/value page that says its backend is down ([9e80a0a](https://github.com/this-is-tobi/rta/commit/9e80a0a9d4cb708647e5ffc23e431b1844db2568))
* **tui:** draw tiles in sections under a header row that says what a fold hides ([6b8195d](https://github.com/this-is-tobi/rta/commit/6b8195dc3a8f00d63f0786e458726c8861cf8b7e))
* **tui:** edit a profile's palette from the theme editor ([021d9dd](https://github.com/this-is-tobi/rta/commit/021d9ddb974738a580100e86949b5c349f54870e))
* **tui:** fold a section with enter, space, z or a click, Z for all, and move it by its header ([0b75a9c](https://github.com/this-is-tobi/rta/commit/0b75a9cb6f5a44f8d15d4a1137078dfee1e2a131))
* **tui:** repaint the screen when the environment in force changes ([8c748ff](https://github.com/this-is-tobi/rta/commit/8c748ff08895a717965f52ee2d76caf0a0466879))
* **view:** a key/value page can hand a program its numbers ([011e6c8](https://github.com/this-is-tobi/rta/commit/011e6c86170355d45a2feccb2616adede22e41b8))


### Bug Fixes

* **agent:** a call that names no record is no longer shown as an empty one ([a46a50c](https://github.com/this-is-tobi/rta/commit/a46a50c9b5cec5cc29e48467180115e16fc7cfeb))
* **agent:** a ttl answer binds its grant to the plugin build like grant allow does ([a61428b](https://github.com/this-is-tobi/rta/commit/a61428bff52dbf02a25dca833070c63403263edf))
* **app:** a profile or view name that is not plain is listed as a name, so it stays one line ([f4e152d](https://github.com/this-is-tobi/rta/commit/f4e152dc34ce2a96a1a0325e4353d8c77f0a99c8))
* **cli:** --set completion says which capabilities a key does not reach ([50eaa0a](https://github.com/this-is-tobi/rta/commit/50eaa0a8566d7613c71cbb7e68dea6ef47a179ff))
* **cli:** a fence refusal names --no-profile as the way across for one call ([7001606](https://github.com/this-is-tobi/rta/commit/7001606f69032fce725a936d083c17d1e8267e35))
* **cli:** a passphrase the command line refuses is no longer offered there ([f911cd0](https://github.com/this-is-tobi/rta/commit/f911cd06cdd6b12cde38e9e76945b0390f47557e))
* **cli:** a restated fence says a fence came off, not that a default was dropped ([cdcec42](https://github.com/this-is-tobi/rta/commit/cdcec425aa6522d2fcf3b49e50d6a6e6362336d4))
* **cli:** explain says a scope input is named by the call and never by a profile ([5347400](https://github.com/this-is-tobi/rta/commit/53474009e59aee50141696bef9f44c4015e33571))
* **cli:** the profile set example runs as written, and a test holds it to that ([309962c](https://github.com/this-is-tobi/rta/commit/309962ceb1d30c2fa5d9d171f6eee36fc26a6c7e))
* **config:** config check names a view whose name no writer would make ([9653674](https://github.com/this-is-tobi/rta/commit/9653674fb1d7f68f9e767e4635f24198fc1b6361))
* **dashboard:** a file that arranges no screen is not offered as a menu of screens ([fb3429a](https://github.com/this-is-tobi/rta/commit/fb3429aaaa0fc9ef6fca225377e81aaa425b4f8e))
* **dashboard:** views counts the entries a view states, and says entries ([4392ab6](https://github.com/this-is-tobi/rta/commit/4392ab6a221daa163860862882c177f206c83a38))
* **grant:** a flag given beside a role is hinted at a way that exists ([846911c](https://github.com/this-is-tobi/rta/commit/846911c558023c8645a0cfb003337ede8641be4d))
* **grant:** a refused shared flag is no longer reported against a row nobody wrote ([929bdab](https://github.com/this-is-tobi/rta/commit/929bdabc97a95f0a28d3b6e76f951bf1632827f8))
* **grant:** a revoked bundle names the call that issued it and keeps the note ([188e7ba](https://github.com/this-is-tobi/rta/commit/188e7ba8885e4d0a2bc626f1c2097a1be20b07e3))
* **grant:** an unknown connection of an environment is refused like grant allow refuses it ([458f220](https://github.com/this-is-tobi/rta/commit/458f220d1ce7fb2ab3d5cf4dfea745ad32418b7d))
* **grant:** say why a grant on an unusable profile will be refused ([84490b1](https://github.com/this-is-tobi/rta/commit/84490b1547c5b9bee8e89eb41b4f46a483f3716e))
* **kv:** a flag or an argument that moved says where it went ([bdfcaa6](https://github.com/this-is-tobi/rta/commit/bdfcaa67d77e7cae16da761e574e266473a54aca))
* **kv:** a listing shows every key's name as it is, so no two differing names read alike ([77e44b7](https://github.com/this-is-tobi/rta/commit/77e44b75eb654ff1d295536fb3d750541ce4cb9b))
* **kv:** a passphrase from the environment does not start a store session ([75aa419](https://github.com/this-is-tobi/rta/commit/75aa419a3b2d9c9bdf97cd5084af73609dc84ced))
* **kv:** a search for delete or deleted finds kv.rm and kv.restore ([b3447de](https://github.com/this-is-tobi/rta/commit/b3447de43f326bbd7f5325dabb06de26629eff10))
* **kv:** the tree draws a key that is also a folder ([704f4ff](https://github.com/this-is-tobi/rta/commit/704f4ff5a3ef611d19592fd2ada3c854527be545))
* **mcp:** a blank fenced argument is told apart from one outside the list ([4941d68](https://github.com/this-is-tobi/rta/commit/4941d687fac5df783443e4e690c4431c2aa449b4))
* **mcp:** host refusals name the tool the agent called, not the capability ID ([5b42354](https://github.com/this-is-tobi/rta/commit/5b423544e1106313cd5f02d6b724a2ec24938aed))
* **mcp:** the handshake says some reads need a grant ([3fc45a0](https://github.com/this-is-tobi/rta/commit/3fc45a0eb8cfd09781df1a5295168727bd269dab))
* **plugin-doc:** a config key shared by several capabilities is described for each ([f99dffc](https://github.com/this-is-tobi/rta/commit/f99dffc19bbf3ea1910fee3942915e6cab15944d))
* **profile:** a fence refusal says the connection states what a call has to name ([9d72565](https://github.com/this-is-tobi/rta/commit/9d725654bfaa85f29ef5567656fa1d32f47d97ae))
* **profile:** say when a set line is one that every read of its key ignores ([a0d9173](https://github.com/this-is-tobi/rta/commit/a0d917383266d61c52356db230dec7ca1440e5f8))
* **render:** a table keeps a position or a file name whole, or is drawn as records ([03bbda4](https://github.com/this-is-tobi/rta/commit/03bbda4d5e004d7a5078abd287f8557ccbe2abec))
* **theme:** an overview that says its backend is down is drawn as a failure ([d2d668c](https://github.com/this-is-tobi/rta/commit/d2d668c1504366fa830cc51b0f75aa33c5838dde))
* **tui:** a capability's own profile box is not the environment picker ([e88c431](https://github.com/this-is-tobi/rta/commit/e88c431371950b41f3392fe1f0e8dd90509e6303))
* **tui:** a copy does not hold the screen while the clipboard program runs ([db038af](https://github.com/this-is-tobi/rta/commit/db038afe85c8433eb6ef81c55bd7f47cd7a1dcba))
* **tui:** a log position in a tile is not cut in its middle like a path ([70fa3ca](https://github.com/this-is-tobi/rta/commit/70fa3cae6795ebc606a1cfe58dcbb53709e30a96))
* **tui:** a value outside the fence is refused at its box, with the values first ([3f3d6f6](https://github.com/this-is-tobi/rta/commit/3f3d6f601d8cd08ec5135fdd004f1f60e01397a1))
* **tui:** an untouched editor save no longer writes a toggle that was never set ([e20d373](https://github.com/this-is-tobi/rta/commit/e20d3735c3ad1ff318724a3fdfd5ba70a0898caa))
* **tui:** an untouched toggle is not an answer the picker keeps ([f8e0946](https://github.com/this-is-tobi/rta/commit/f8e0946430981885f70594a8c238cef68c14cde2))
* **tui:** keep the environment badge in brackets where the terminal has no colour ([7c437eb](https://github.com/this-is-tobi/rta/commit/7c437eb0131891aa2a8411f49c213d72342c21f8))
* **tui:** the dashboard header shows a view's name as a name, never as terminal input ([1dfeb2c](https://github.com/this-is-tobi/rta/commit/1dfeb2c6bd3a6f1561c91c0a4d7336f12609aec1))
* **tui:** the profiles pane puts an environment's screen ahead of the connections that cut it off ([1636159](https://github.com/this-is-tobi/rta/commit/1636159d1724aeafc48a20fe849e7454d7fb9ae3))
* **tui:** the profiles pane says a credential is mapped, not resolved ([bcda7ec](https://github.com/this-is-tobi/rta/commit/bcda7ec229a43a0919f994b857dc27f8baf86901))


### Performance Improvements

* **profile:** a connection that states no set line is not scanned for scopes ([13b5b03](https://github.com/this-is-tobi/rta/commit/13b5b034597ba0d49df5c6d0806d8109b6324bba))


### Dependencies

* **make:** ci runs the one race-mode test pass the pipeline makes ([565c582](https://github.com/this-is-tobi/rta/commit/565c582928699cd2fef62791bb2a0fa6fbe950c4))

## [0.39.0](https://github.com/this-is-tobi/rta/compare/v0.38.1...v0.39.0) (2026-10-13)


### Features

* **builtin:** the words a task is said in are keywords, and a test holds it ([20d0cef](https://github.com/this-is-tobi/rta/commit/20d0cef92d67fcc1878414907aa9623ecbbc861c))
* **cli:** --no-profile leaves the switched-on environment for one call ([b6810b7](https://github.com/this-is-tobi/rta/commit/b6810b74d6d0f1672cf19ba0c420b435f79c75d9))
* **grant:** grant issue --profile issues everything an environment covers ([5358bb8](https://github.com/this-is-tobi/rta/commit/5358bb87fe15f66dc8ab88a565fd24c8623e8f08))
* **mcp:** a tool shows the words it is also called ([0174e13](https://github.com/this-is-tobi/rta/commit/0174e1373be14992f89c5d733de4da5ed47604a3))
* **mcp:** the handshake names the areas a server offers ([fdf56ab](https://github.com/this-is-tobi/rta/commit/fdf56ab111488ae0fd0997059978e2481615feca))
* **plugin:** a switch can declare which input it widens ([05767fd](https://github.com/this-is-tobi/rta/commit/05767fdcc153546e3dff3779130ed90ab922e5a6))
* **profile:** a plugin entry can state an only: allowlist per input ([884e64c](https://github.com/this-is-tobi/rta/commit/884e64c2cedc6d956023d2d392332b5f29df39e7))
* **profile:** completion offers only what the profile's fence allows ([4edea6d](https://github.com/this-is-tobi/rta/commit/4edea6da836a24f67fc46e4cdcac619bcd183c5a))
* **profile:** hold every call to the only: list of the connection it resolves through ([f77d5c5](https://github.com/this-is-tobi/rta/commit/f77d5c50e95f15c6e065f3a98d43a42d3c2289b2))
* **recent:** the shortlist of what was used is kept per profile ([28e2015](https://github.com/this-is-tobi/rta/commit/28e2015419057552d9f06fcc9188cf0501f38e0b))


### Bug Fixes

* **cli:** a forward that removes a fence says a fence was removed ([b27a428](https://github.com/this-is-tobi/rta/commit/b27a428541ed55b3970a60a10fc44e1db99308b3))
* **grant:** a profiled grant counts only the capabilities it can cover ([02924d9](https://github.com/this-is-tobi/rta/commit/02924d93b76c846473899d45a75f676cf004e2ed))
* **grant:** an environment's name in revoke and renew takes every connection in it ([fe64456](https://github.com/this-is-tobi/rta/commit/fe64456375ee9d7c306afd85ab1d49a8653601e8))
* **grant:** none needs a grant says until a profile names one, wherever grants are counted ([d8c36f3](https://github.com/this-is-tobi/rta/commit/d8c36f3ee7b97abfa25d4088fd1b7838f0bd28d1))
* **grant:** target completion offers what a profile makes grantable, reads included ([fbec4c6](https://github.com/this-is-tobi/rta/commit/fbec4c65a3a45f963f3edbd4d00ac582771046e6))
* **grant:** the inactive-environment note says to switch the environment on, not a connection ([1a0e4dd](https://github.com/this-is-tobi/rta/commit/1a0e4dd59e19a0f532ca5f009ef8c234d9033e42))
* **mcp:** a profile that cannot be used says why in the row's note ([98d41ab](https://github.com/this-is-tobi/rta/commit/98d41abf59c0a810748357a97eeabf3e90c066e0))
* **profile:** a fence is not the default of an input a grant names as scope ([7248a80](https://github.com/this-is-tobi/rta/commit/7248a8047acd730cd1521feacfd2e24a7d4f5365))
* **profile:** lookup names secrets-from among the keys an entry takes ([fa299e5](https://github.com/this-is-tobi/rta/commit/fa299e5b5a2d5aa65596cecd3c5fb9fc46b9e610))
* **tui:** a refused connection save keeps the form and what was typed ([cfbe9cb](https://github.com/this-is-tobi/rta/commit/cfbe9cb2b7a95836f150ed071fdc758aa84cfdc8))

## [0.38.1](https://github.com/this-is-tobi/rta/compare/v0.38.0...v0.38.1) (2026-10-12)


### Bug Fixes

* **cli:** a flag given no value names the options it takes ([363a07e](https://github.com/this-is-tobi/rta/commit/363a07ebbbb5384c99e930e277bf18aeed05153c))
* **cli:** a plugin's integer default shows in --help ([a893acf](https://github.com/this-is-tobi/rta/commit/a893acfff858d05c322a3e4c2d8348e03de7984f))
* **cli:** a word that is a flag's name is told it takes two dashes ([4216dbd](https://github.com/this-is-tobi/rta/commit/4216dbd2732340d505cc3f9fb980b1dcd9346e97))
* **dashboard:** the view receipt says how a profile selects it ([fb43386](https://github.com/this-is-tobi/rta/commit/fb43386c1043bc2d11176ac3f655c50036d8ab19))
* **doctor:** a profile that reads the store says when there is no store ([7311841](https://github.com/this-is-tobi/rta/commit/73118417fa175589f6cf65eb2e7f2812190c36e4))
* **doctor:** the capabilities row says installed plugins as well as $PATH ([59fcf53](https://github.com/this-is-tobi/rta/commit/59fcf537ddea4958c83ee0f12b470c84b078ee20))
* **explain:** the card shows no default for an input that has none ([e8ab349](https://github.com/this-is-tobi/rta/commit/e8ab34906d4a4ee8e4c72188cd379a65d46c8307))
* **fs:** a missing path and invalid base64 say what to change ([cde27b0](https://github.com/this-is-tobi/rta/commit/cde27b0bd7a022a95ce42a450965f3efe4ffae7e))
* **grant:** the receipt says when a grant names no profile for a plugin that has some ([f1fd32d](https://github.com/this-is-tobi/rta/commit/f1fd32d6a8e989f8fc5a044744d9a3e42e2fad21))
* **kv:** a credential mapped onto an entry says when there is no store ([02ae481](https://github.com/this-is-tobi/rta/commit/02ae481a00915f38ef5aeb97c6036d8e4df594cf))
* **kv:** the call that makes the store says so ([93693d8](https://github.com/this-is-tobi/rta/commit/93693d886b5303f2f5b105ab441b4ca38d38c613))
* **mcp:** a credential or tunnel failure is recorded with its code and cause ([04f7911](https://github.com/this-is-tobi/rta/commit/04f7911b210aac0c48fe692386675333473ec9ed))
* **mcp:** a tool's text names its siblings and the covering grant as a model needs them ([12d757d](https://github.com/this-is-tobi/rta/commit/12d757dbe14edbd217649490b9bc8e3d1282b9ee))
* **mcp:** the accepted-arguments hint names profile ([369aaba](https://github.com/this-is-tobi/rta/commit/369aaba35e729de4e761961d6f986c6a54f0c437))
* **mcp:** the handshake says a safety class is what the gate asks ([3fb17ce](https://github.com/this-is-tobi/rta/commit/3fb17ce62551b9a579c12228dde8a9702f93bd73))
* **plugin:** a capability of a plugin waiting for approval is told to trust it ([74b5ac5](https://github.com/this-is-tobi/rta/commit/74b5ac56d33772c5bd9163dd3010ee29ada9948a))
* **plugin:** a mistyped plugin name is answered with the name it was near ([24456f4](https://github.com/this-is-tobi/rta/commit/24456f4a6583d631db9e101af0140ce42c2e931c))
* **plugin:** the install and search lines count what the gate asks a grant for ([b83d3cc](https://github.com/this-is-tobi/rta/commit/b83d3cc284c648d669a844c8a1715631b35e948e))
* **profile:** an ad hoc refusal names the flags the call typed ([3356eac](https://github.com/this-is-tobi/rta/commit/3356eacc3f64f8db2e0546fcb739274d48058cc3))
* **profile:** the badge says which typed values replace the environment's ([c7a1790](https://github.com/this-is-tobi/rta/commit/c7a1790cad194aa049f2896b3b76b2b8358d8c7c))
* **tui:** a fast submit goes back to the box tab left with an error ([fc80180](https://github.com/this-is-tobi/rta/commit/fc801809d195ca569daddee5fb666a592f8443cf))
* **tui:** a write that succeeded is not repeated by the refresh key ([aa01340](https://github.com/this-is-tobi/rta/commit/aa013408556372f84b3cde8c1af35c17dfa3fa4f))
* **tui:** guidance is not drawn as a success ([c2ee412](https://github.com/this-is-tobi/rta/commit/c2ee4126b373d80877403d3b88da45c2f9c10089))
* **tui:** the allow form says nothing changed when nothing was granted ([8547e62](https://github.com/this-is-tobi/rta/commit/8547e624264955445f0eac518fd30d3750ec6aff))
* **tui:** the search names the install for a plugin typed as part of a capability ([aef5905](https://github.com/this-is-tobi/rta/commit/aef5905a7559f1d9b345e06350a0cd3cbb678aae))


### Dependencies

* **deps:** move to Go 1.26.9 and golang.org/x/net v0.60.0, fixing twelve reachable advisories ([35eef7a](https://github.com/this-is-tobi/rta/commit/35eef7a773503ab2f9d700e3a0ad6be8bb30f50f))

## [0.38.0](https://github.com/this-is-tobi/rta/compare/v0.37.0...v0.38.0) (2026-10-07)


### Features

* **app:** --kube, --secret and --secrets-from state a connection for one call ([a282abb](https://github.com/this-is-tobi/rta/commit/a282abb211ba474db1512887d3d1c5f71917b2cc))
* **app:** config, check, edit and doctor know the files, and a receipt names the one it wrote ([2731640](https://github.com/this-is-tobi/rta/commit/2731640ee5fd5cdb0d0b6bb228d9d66fd361a472))
* **app:** dashboard commands take --view, a profile selects a view, and views are listed ([4fd1fb0](https://github.com/this-is-tobi/rta/commit/4fd1fb0c1facd22a6e9247943d1e97daa60afd7e))
* **config:** a dashboard can have named views, and a profile selects the one it shows ([f3db61a](https://github.com/this-is-tobi/rta/commit/f3db61a4fc33c29c64b3494cdddd7204255e371a))
* **config:** the configuration is a file and the config.d directory beside it ([6952db5](https://github.com/this-is-tobi/rta/commit/6952db5f7214385e8078d6e96817bac5674c509c))
* **profile:** a connection typed on one command line is held to what a stored one is ([5e5f490](https://github.com/this-is-tobi/rta/commit/5e5f4908eeada2a411a4aeb8da90590c8f61854a))
* **tui:** the environment picker ends in an ad hoc connection stated in the form ([974eed4](https://github.com/this-is-tobi/rta/commit/974eed4e3b95771b19364b2de4fe5f5bd883dee1))
* **tui:** the V key draws another view, and the arrangement is written to the view on screen ([111d524](https://github.com/this-is-tobi/rta/commit/111d52465db66bbdddb9bbe354880a448f745648))


### Bug Fixes

* **profile:** an ad hoc connection reads no variable a profile owns ([1f83a74](https://github.com/this-is-tobi/rta/commit/1f83a74927e8b6181f99c7773683f5c9a2b1c523))


### Code Refactoring

* **profile:** one sentence says where an ad hoc call went ([eb0566a](https://github.com/this-is-tobi/rta/commit/eb0566a36d59ffa07d1f0206b551266dce5a948c))

## [0.37.0](https://github.com/this-is-tobi/rta/compare/v0.36.0...v0.37.0) (2026-10-06)


### ⚠ BREAKING CHANGES

* **cli:** the pretty output of gen password, gen token, gen uuid and http get, post, put and delete is the bare value when stdout is not a terminal; -o json gives the whole view.

### Features

* **agent:** the page and the card an operator answers on say when the call reveals a value ([e51a2f5](https://github.com/this-is-tobi/rta/commit/e51a2f54f501500d7dc05157123322a8dad69efc))
* **agent:** the record says when a call handed the agent a stored value, and the log filters on it ([63e52c7](https://github.com/this-is-tobi/rta/commit/63e52c7b343cf2fe90b57b08d48daeff5a0c8e14))
* **cli:** a command whose answer is one value prints that value into a pipe ([3515c45](https://github.com/this-is-tobi/rta/commit/3515c45db27ab15db8cfbbd9ba0061ed6cdeba5c))
* **grant:** allowing a reveal with no record named says it reveals every record it reaches ([03668f1](https://github.com/this-is-tobi/rta/commit/03668f1d017237ea72a717567aa97efd47b1742c))
* **mcp:** a reveal says what it returns in rta's words, and the handshake says what to do with it ([287d071](https://github.com/this-is-tobi/rta/commit/287d071913b06518169ab12d5aefd4a84e247ac4))

## [0.36.0](https://github.com/this-is-tobi/rta/compare/v0.35.0...v0.36.0) (2026-10-05)


### ⚠ BREAKING CHANGES

* **tui:** a on the queue no longer opens the form (A does), and x on a roster row revokes at once instead of opening the form.
* **tui:** from a cold start p, t, f, b, H and q are now letters of a search; select a tile first, or use : to browse and ctrl+c to quit.
* **mcp:** a parked call that nobody answered returns core.consent.expired to the agent instead of core.grant.required; the record's code is unchanged.
* **builtin:** the shared keys plugins.net.timeout, plugins.fs.limit, plugins.fs.depth and plugins.audit.timeout are no longer read; a config file or profile that sets one sets nothing until it names the capability.
* **net:** `rta net info` is `rta net overview`, the MCP tool net_info is net_overview, and a grant, lock, role or dashboard entry naming net.info names net.overview now.
* **note:** the id of note.done, note.reopen and note.rm is an array of strings instead of an integer, so an MCP call sends {"id": ["3"]}, and note.done.notatodo is no longer an error.
* **agent:** `agent overview` has no `refused` row; `needs your grant`, `malformed or unknown calls` and `refused otherwise` replace it.
* **grant:** `grant list -o json` is always a single table; the roles in force are on `grant list --detail`, and the table has an `Expires At` column.
* **init:** `rta init` no longer asks for an output format or dashboard tiles and no longer writes the config file; use `rta dashboard add` or `+` in the TUI for tiles. Without a terminal it exits 3 instead of 1 when it has registrations to ask about.
* **doctor:** `rta doctor` exits 1 when a row is an error (it exited 0 whatever it found), and reports first-run emptiness as ok where it reported info.
* **app:** the `approvals` key of the `plugin untrust` answer is now `approvals withdrawn` (`approvals to withdraw` under --dry-run), and a new `approvals left` key follows it.
* **paths:** on macOS rta reads $XDG_CONFIG_HOME/rta or ~/.config/rta instead of ~/Library/Application Support/rta. Move the files with the command `rta doctor` prints.

### Features

* **agent:** allow shows the call it is releasing, and says when it cannot work ([00f08fc](https://github.com/this-is-tobi/rta/commit/00f08fc7aa4e4d37a54ee9393b82294b99bd5dbb))
* **agent:** the log is one line per call, filterable, and says how many it left out ([4435418](https://github.com/this-is-tobi/rta/commit/443541852ac367a345e935158b6a1a961909a4f1))
* **app:** `plugin install` of a first-party plugin offers to attach the first-party index ([93024e5](https://github.com/this-is-tobi/rta/commit/93024e5f76d7d577c2c6843f21b653970a3e820d))
* **app:** a destructive command at a terminal shows what it would do and asks ([2701606](https://github.com/this-is-tobi/rta/commit/2701606d899197401848be084605aafb39230faf))
* **app:** a wrong guess is answered with the command that means it ([ee9be5d](https://github.com/this-is-tobi/rta/commit/ee9be5d9220fa4fd7f819775ef09dfcc95ae7fdb))
* **app:** help wraps at the terminal, opens with where to start, and lists flags that apply ([8dcb656](https://github.com/this-is-tobi/rta/commit/8dcb656c81c25529288b551cdb2f5a8ea9540691))
* **app:** plugin list and doctor keep a row for a plugin that failed to start ([e24a7dd](https://github.com/this-is-tobi/rta/commit/e24a7ddeabb3198037cf614adbba934fbd9470f3))
* **app:** pluginWordHint names a first-party or broken plugin where a command was typed ([b12f817](https://github.com/this-is-tobi/rta/commit/b12f8177d4650b0d70646055691e7a69ff43a2c5))
* **app:** profile rm and the plugin removals ask at a terminal, with their own preview ([9ba5368](https://github.com/this-is-tobi/rta/commit/9ba53681a986b6d1a095ea7ccfdabc6183327e14))
* **app:** the daily commands show examples under --help ([b84579e](https://github.com/this-is-tobi/rta/commit/b84579ec4e075282e1e4d6160f7c76949559191e))
* **app:** the foot of rta --help says what to type first ([1e42056](https://github.com/this-is-tobi/rta/commit/1e4205619f39f685a1dde289e3856a9f0ceba876))
* **app:** verb synonyms are hidden aliases everywhere, and rta lock &lt;name&gt; means lock add ([160117d](https://github.com/this-is-tobi/rta/commit/160117d411988a292babbdb512dfffc3abcf1846))
* **audit:** say where rta is registered, from the files audit clients already reads ([f84fa51](https://github.com/this-is-tobi/rta/commit/f84fa51b041850a2eb4cee08a8b8cbd7800f630c))
* **builtin:** a setting that means different things to different commands is keyed to one ([7e83d26](https://github.com/this-is-tobi/rta/commit/7e83d2692eb0e30a8d981b502dbeb8f5a6918e60))
* **cli:** a capability's declared examples are printed in --help and on the explain card ([a6ad128](https://github.com/this-is-tobi/rta/commit/a6ad1283e730402ce6cab8e7a913665f2f72380a))
* **cli:** a capability's search keywords find it in explain and in an unknown command's hint ([f617cc5](https://github.com/this-is-tobi/rta/commit/f617cc58409ed5e10bc43b74d6de40710b380ad9))
* **cli:** a command that takes several ids says so, and its completion drops what is typed or gone ([6956f44](https://github.com/this-is-tobi/rta/commit/6956f4493de64e6c803fb15a3b4db799ad33d7bd))
* **cli:** a declared one-letter flag is registered, and a duration is a flag of that type ([878f937](https://github.com/this-is-tobi/rta/commit/878f937fb975fd02fbff6cb9ef34e352391d55e6))
* **config:** a config file with nothing in it opens on the starter, as no file does ([9f659e7](https://github.com/this-is-tobi/rta/commit/9f659e78517f5fcdaca567fd36253257a46b9cae))
* **config:** a file rta creates comes with the schema its header names ([3c18dd0](https://github.com/this-is-tobi/rta/commit/3c18dd006eb1f7a0716339775b6ec7d3aa2e7c69))
* **config:** a key that is the end of a dotted one is told the spelling it was meant for ([2432027](https://github.com/this-is-tobi/rta/commit/2432027b350e0d3d52d9553e9e2e3e15ed041af0))
* **config:** a plugins: key is read and written nested, never as a dotted key ([d5011a9](https://github.com/this-is-tobi/rta/commit/d5011a919d22492b7ce060588544f6f790bb6966))
* **config:** a stated key can be found by its line, and a misspelt one names its neighbour ([722e370](https://github.com/this-is-tobi/rta/commit/722e37003c3ea3b7c156030dc23011baa65e9a43))
* **config:** a write keeps the comments, order and unknown keys of the file it changes ([38de0c7](https://github.com/this-is-tobi/rta/commit/38de0c737aaa793b80831520649f8bff1d501069))
* **config:** any interactive command names a config left at the old macOS location ([2538220](https://github.com/this-is-tobi/rta/commit/25382207a0c538a65a73e72884debdc9cf8ce01b))
* **config:** check names the keys of the file rta ignores, with the likely fix ([c897cdb](https://github.com/this-is-tobi/rta/commit/c897cdbd15800cb4b96dc9ef45e836ae6723c823))
* **config:** replace, a commented starter, and a schema modeline in the header ([b2ae357](https://github.com/this-is-tobi/rta/commit/b2ae3576fd74e973ce901e493984ea950fb1fbe4))
* **config:** rta config is the front door to the config file ([778c6f5](https://github.com/this-is-tobi/rta/commit/778c6f59ec5a8145d1bf43be1d1b24f74ed05804))
* **config:** rta config set output says when RTA_OUTPUT outranks the file ([02c5835](https://github.com/this-is-tobi/rta/commit/02c5835fa9b54cc0b960ccec03f29881f9a83263))
* **doctor:** a dashboard tile whose capability no longer exists is a warning ([8871109](https://github.com/this-is-tobi/rta/commit/88711095569af8b80fa632566874073d41044b2b))
* **doctor:** each config key rta does not read is a warning row with its line ([d7fca57](https://github.com/this-is-tobi/rta/commit/d7fca57c21e8e145ad2938d8b75d97979ba2bd30))
* **doctor:** the report reads as a verdict, in the order of what needs you, and gates on its exit ([4113260](https://github.com/this-is-tobi/rta/commit/411326066ada5ec79ffadc2958ba4810cba94d2f))
* **editor:** one place that picks the editor and hands it the terminal ([3e18909](https://github.com/this-is-tobi/rta/commit/3e18909a8e3505a5cb9997e7e9e97eb9dbb5eddb))
* **format:** a window can be written in days ([129fb93](https://github.com/this-is-tobi/rta/commit/129fb93ba537c0751aabf635b85811f3755e01ce))
* **grant:** receipts say what was revoked, how to put it back, and how much was granted ([a54ad0d](https://github.com/this-is-tobi/rta/commit/a54ad0de279c2a83d8dcd64cb9e86d8be75f6921))
* **grant:** the roster is one short line per grant, one table whatever is in force ([caad77b](https://github.com/this-is-tobi/rta/commit/caad77bb8137b0486163953df1fa1e9dc7cf06ab))
* **help:** the first step to connect an agent is rta init, as the quickstart and the README say ([b1123b4](https://github.com/this-is-tobi/rta/commit/b1123b43b12a5ea6acd4be67533de4a3357b9601))
* **http:** a JSON body goes out as JSON, every request names itself, and --data-file ([00453d6](https://github.com/this-is-tobi/rta/commit/00453d62374db78fa183757b7a7ec844dfff36b0))
* **http:** curl's --data [@file](https://github.com/file) is refused at a terminal and points at --data-file ([4a4b661](https://github.com/this-is-tobi/rta/commit/4a4b66157331917bf0ecd6cf7f336f128d2df5ff))
* **init:** a first-run assistant that connects the agent clients and writes no config ([8eff397](https://github.com/this-is-tobi/rta/commit/8eff397c988f9384f85c58ba497079146350d579))
* **init:** offer the first-party plugin index at a terminal instead of printing the command ([1d0ab37](https://github.com/this-is-tobi/rta/commit/1d0ab379eda862c33169a831c9b7d0ebec7aaafb))
* **kv:** ask for the passphrase before the value, and twice when it creates the store ([7bc6de6](https://github.com/this-is-tobi/rta/commit/7bc6de65eba3aea1a68b537d3104044bdd6d31de))
* **kv:** kv get, env, copy and edit declare that they reveal a stored value ([30bf36d](https://github.com/this-is-tobi/rta/commit/30bf36d1699064babaa3038c67bc322ac8e06efa))
* **kv:** name the keys in a folder when one is given for a key, and let kv list take a folder ([419cc50](https://github.com/this-is-tobi/rta/commit/419cc50b7f51958ec60b2ce4672fd6003f57f4a1))
* **lockdown:** a lock can stand on every agent, and a lock window can be in days ([2a8625f](https://github.com/this-is-tobi/rta/commit/2a8625f92e6d455864fc839a8bacb2c30441e092))
* **lock:** lock add --all freezes every agent, and a name nobody used is said so ([7cae53c](https://github.com/this-is-tobi/rta/commit/7cae53cd93e0f1bde2772ba283130fa4a005e96b))
* **match:** name the two floors a hint can trust ([d353145](https://github.com/this-is-tobi/rta/commit/d353145223a68748c11c7aed0c53f087bcf898f6))
* **match:** one word matcher for search, explain and the unknown-command hint ([db25f1b](https://github.com/this-is-tobi/rta/commit/db25f1b027d4a816493f8f86145c2d4f6c7b8205))
* **mcp:** a duration input is published with its pattern and range, and a number needs a unit ([e28bccd](https://github.com/this-is-tobi/rta/commit/e28bccd4a262922dd53fcb147316475bab85813b))
* **mcp:** a tool shows the text a capability wrote for the model in place of its description ([1f6e25a](https://github.com/this-is-tobi/rta/commit/1f6e25a8103d8bb5584723922360d9d36691177c))
* **mcp:** install says where it registered, takes the server's options and re-registers ([5224728](https://github.com/this-is-tobi/rta/commit/5224728a7f50190b34ae83793fb1915f53a96fc9))
* **mcp:** install with no client lists the clients and marks the ones found here ([354bdc7](https://github.com/this-is-tobi/rta/commit/354bdc7148d817e665d8757b88cf1f707dae9d61))
* **net:** the network overview is net.overview, as every other plugin's is named ([2775ee6](https://github.com/this-is-tobi/rta/commit/2775ee6313d5644aea1ddad9b006cb26bdbb9019))
* **note:** done, reopen and rm take several ids, and done on a plain note checks it off ([6105ff6](https://github.com/this-is-tobi/rta/commit/6105ff69a25f2094117b069e1c71d1d329215a05))
* **note:** due dates take the forms people type, and the Due column names the day ([b279406](https://github.com/this-is-tobi/rta/commit/b279406bd25ff7ea98f37c1db724e6bbe08e721b))
* **paths:** keep the config in $XDG_CONFIG_HOME/rta, else ~/.config/rta, on every OS ([1314a4f](https://github.com/this-is-tobi/rta/commit/1314a4f40315868216c1509089e0d5c05cb7594b))
* **plugin:** a capability can declare examples that cannot go stale ([a14ed2a](https://github.com/this-is-tobi/rta/commit/a14ed2a51a56c1d007b951d633aa1aef21227d1d))
* **plugin:** a capability can declare that it reveals what a masked view withholds ([8ed2c6f](https://github.com/this-is-tobi/rta/commit/8ed2c6f186a518e1c18d9ddb57c0f0f6ea577afe))
* **plugin:** a capability can declare the words people search it by ([4b74c61](https://github.com/this-is-tobi/rta/commit/4b74c617db9938895ac073b133dad79d0c83f81a))
* **plugin:** a capability can name the one value that is its whole answer ([e67e5a1](https://github.com/this-is-tobi/rta/commit/e67e5a165d8696ef1663266cf0162c96735bd6f6))
* **plugin:** a capability can write separate text for the agent that reads its tool ([9692434](https://github.com/this-is-tobi/rta/commit/96924346ec1d3057e5ee1ba37bb196aad036da05))
* **plugin:** an input can be a duration written with its unit ([8265601](https://github.com/this-is-tobi/rta/commit/82656014b3763700f10113a0188e524952892321))
* **plugin:** an input can declare a one-letter flag ([5fde061](https://github.com/this-is-tobi/rta/commit/5fde061c4dc8e2ae5ffb68e8ca24a62f1d1fd459))
* **plugin:** an upgrade that newly declares a revealing capability is held back and named ([2c2a562](https://github.com/this-is-tobi/rta/commit/2c2a56220fd917dee4a0e001c601e053771956d2))
* **plugindist:** a capability of a first-party plugin names the plugin ([4050217](https://github.com/this-is-tobi/rta/commit/405021702529c1dee4a5b4e4bdce691c4f639060))
* **plugindist:** the twelve first-party plugin names are known to the binary ([4f8fc2a](https://github.com/this-is-tobi/rta/commit/4f8fc2a1997c6bb3191d2873ae94e6aa19ea845a))
* **pluginhost:** a plugin that cannot start says how to stop launching it ([f4354a6](https://github.com/this-is-tobi/rta/commit/f4354a6018c83e125481c9a1484ca8e9acbe78f2))
* **plugin:** the grammar of a duration is published as a pattern a schema can carry ([be9fef9](https://github.com/this-is-tobi/rta/commit/be9fef9b6cc36635faf31aa442a9813cc5e4441c))
* **profile:** a profile naming a first-party plugin that is not installed names the install ([3064989](https://github.com/this-is-tobi/rta/commit/30649894d027ae0ff83424c36de5346023d06b65))
* **profile:** the environment that is on is named before the commands it acts on ([19213a4](https://github.com/this-is-tobi/rta/commit/19213a4d4b825835c3299845f4cfa113113c4ab2))
* **render:** pretty output is drawn in ASCII under a locale that cannot show a box ([9f006b2](https://github.com/this-is-tobi/rta/commit/9f006b248fd5f6546c344d2c893c15decdc5d3b9))
* **sdktest:** a mask must say where the value can be read, and a reveal must not mask itself ([ed1761f](https://github.com/this-is-tobi/rta/commit/ed1761f9f3fb437544f1e33b8c35ea803402c763))
* **sdktest:** a plugin's agent-facing words and time inputs are held to the catalogue's rules ([3360e61](https://github.com/this-is-tobi/rta/commit/3360e61642ad18b8fcd298e9cc07906573472194))
* **sys:** the processes ps cannot rank are a one-line note, not a warning on every run ([dcd389d](https://github.com/this-is-tobi/rta/commit/dcd389d53a872f915fd6387bab9a9de6fdc3044c))
* **tui:** a call parked for you shows on every screen, and w answers it from anywhere ([af5e7be](https://github.com/this-is-tobi/rta/commit/af5e7be0d2387ba9cf61f4feabba4bd09133e39e))
* **tui:** a form box holds a duration to its grammar and range as it is typed ([d92405a](https://github.com/this-is-tobi/rta/commit/d92405a3606afff270a456cc270cbeeffa8bdab1))
* **tui:** a tile too narrow for a table draws one line per row, and cuts a path in the middle ([dcc3fe6](https://github.com/this-is-tobi/rta/commit/dcc3fe6cc78738340dec97bff8e11b5bd1af3302))
* **tui:** a tile with nothing to say from where rta was started is a muted sentence, not an error ([fc621ab](https://github.com/this-is-tobi/rta/commit/fc621aba00b43bcef15336fa2910cab8a7f6626f))
* **tui:** an action that leads to a read with nothing left to ask runs it ([9508ff3](https://github.com/this-is-tobi/rta/commit/9508ff3ef7e0fe55e0ae2afd27f942dc072940fd))
* **tui:** an agent's call is answered in one key and one line, with the call on screen ([da299f3](https://github.com/this-is-tobi/rta/commit/da299f32b7631620c99f23790119ec9ccc47432c))
* **tui:** an idle search is one line, and two rows of tiles fit a 24-line terminal ([69fa88a](https://github.com/this-is-tobi/rta/commit/69fa88afd2f484e6f74c41e860e4072005fc14a8))
* **tui:** enter runs a read that needs nothing, and ctrl+s submits any form ([8c96280](https://github.com/this-is-tobi/rta/commit/8c9628014b5304d18d4d35ae6efb5debe75a0c92))
* **tui:** the agent tile says how many parked calls are waiting in its own border ([5abdb02](https://github.com/this-is-tobi/rta/commit/5abdb02cb0f9e7cb697ce70bb961fb03cbe110cd))
* **tui:** the catalogue says who needs a grant, and opens on what an agent can reach ([fd3ce2e](https://github.com/this-is-tobi/rta/commit/fd3ce2ec82d428bd2cf1c11ba5715ece7cdcdde7))
* **tui:** the landing dashboard leads with the machine, the agents and the grants ([2c04c9a](https://github.com/this-is-tobi/rta/commit/2c04c9a650df94e51f8c86df4d4d011ae09c51b6))
* **tui:** the plugins pane lists a plugin that was approved and did not start, with its reason ([49dc7b9](https://github.com/this-is-tobi/rta/commit/49dc7b99a041e89a4e2cf67c97608e3cc6e18168))
* **tui:** the search bar and the catalogue filter ask the shared matcher, keywords included ([68d801f](https://github.com/this-is-tobi/rta/commit/68d801fbcf7dee9655bbf22638e90aee9908f059))
* **tui:** the search names the install for a first-party plugin that is not here ([91b6ce4](https://github.com/this-is-tobi/rta/commit/91b6ce47853b3eea91c2043d2361147af86bb6f3))
* **tui:** typing on the landing screen is a search, and the letters belong to a tile ([bc61b6e](https://github.com/this-is-tobi/rta/commit/bc61b6e9dd853f11e8e91069fdc51de04a3894d9))
* **view:** a table's cursor can name the input that takes it ([db1b3a0](https://github.com/this-is-tobi/rta/commit/db1b3a0afe694281944ef4758e576b69859e1ccb))


### Bug Fixes

* **agent:** a bare allow is for the person shown the call, and the card is cleaned ([72a7c5f](https://github.com/this-is-tobi/rta/commit/72a7c5f9f7c175aa379867d4664dd203922e49cd))
* **agent:** a closed input ends the allow question's line ([ce5e1da](https://github.com/this-is-tobi/rta/commit/ce5e1da14adb194e00ba11a0a00d9eb8da85afa3))
* **agent:** an agent's overview names that agent's last call, not anybody's ([f8056c3](https://github.com/this-is-tobi/rta/commit/f8056c3f5213464117442d3763e2f0e9d05dc745))
* **agent:** the session column joins the compact log only when one agent has several servers ([684a4d3](https://github.com/this-is-tobi/rta/commit/684a4d31daf20d7d11e885fcf446d1720303ff0a))
* **agent:** the session column joins the log only when one agent's servers call in turn ([6ab1d44](https://github.com/this-is-tobi/rta/commit/6ab1d447e12439bc42fc3bacaee7057463fe9dc2))
* **app:** `plugin install` answers the name only for a refusal that is about the name ([6312eca](https://github.com/this-is-tobi/rta/commit/6312ecab72195b594ec3cc056b6a448c48c31dde))
* **app:** `plugin rm` removes, and an empty index listing names the index that works ([d6998e3](https://github.com/this-is-tobi/rta/commit/d6998e3aaa14cc2c4181afd1605f935d382536a2))
* **app:** `plugin untrust --all` with one approval speaks of it, not of them ([3940946](https://github.com/this-is-tobi/rta/commit/394094688e9ab8b7426d22e4d070598c41844155))
* **app:** ^C at the confirmation question says no at once, and ^D no longer runs on from it ([d75e383](https://github.com/this-is-tobi/rta/commit/d75e383bc3b81a19e61649f4f01db2f5ee3a7c24))
* **app:** a first-party plugin's name typed as a command or capability says to install it ([91192d1](https://github.com/this-is-tobi/rta/commit/91192d10f29c5dde029f2f5b8633c208a75c34bc))
* **app:** a flag hint offers what the help lists, and never a credential ([1e72e09](https://github.com/this-is-tobi/rta/commit/1e72e095484127af2a7b119c0e527bc5d98cbd78))
* **app:** a human-only verb the deny list names alone gets no alias, whoever declared it ([505d3ae](https://github.com/this-is-tobi/rta/commit/505d3aed31bc5b4084a6a6ddc9815368acd1ba0b))
* **app:** a synonym of a command is not told it might be a service, and uninstall means remove ([aa36d64](https://github.com/this-is-tobi/rta/commit/aa36d64bb09fa6d5b601fa5f69dcfe5c68aee710))
* **app:** a word that reverses a command is not offered it as the closest match ([2360ac4](https://github.com/this-is-tobi/rta/commit/2360ac403938e8eaf0a9f89203f54211c45c0128))
* **app:** an empty word is not a near miss of every command ([f99528a](https://github.com/this-is-tobi/rta/commit/f99528ab2b0b49abf029d13f6a2c60e56122abb3))
* **app:** an error nothing coded is written as prose whatever -o says ([2e65473](https://github.com/this-is-tobi/rta/commit/2e65473d8bd461cb4fde37efd76ea3086bc496f5))
* **app:** completion help carries the recipe that works, and a terminal is not sent the script ([9149e8b](https://github.com/this-is-tobi/rta/commit/9149e8bcebed1d137e710aba3d663a3b15e66f30))
* **app:** help sent to a pipe is laid out at eighty columns, the width a pager has ([5a54438](https://github.com/this-is-tobi/rta/commit/5a54438224d44507a02d00f6eab321ea76e96e03))
* **app:** plugin index list no longer lists --yes and --dry-run ([f02e8a3](https://github.com/this-is-tobi/rta/commit/f02e8a3a78e7fff5a28f475890417cf5d1a1089e))
* **app:** profile set reads a duration as one and says what it takes when it is not ([3931766](https://github.com/this-is-tobi/rta/commit/393176649d51b6ee6e2a7e7d97cf9068e6d77cf0))
* **app:** rta lock refuses a word that reads as a verb, and a flag with no name asks for one ([7b74e11](https://github.com/this-is-tobi/rta/commit/7b74e1163c37fbec6351b250443264ef769758a5))
* **app:** show is never an alias of a get, so no look at an entry hands over its value ([5f06420](https://github.com/this-is-tobi/rta/commit/5f064205d300880d51320a4c0e83d477e0bbda39))
* **app:** the completion scripts still honour --no-descriptions ([1703a7c](https://github.com/this-is-tobi/rta/commit/1703a7c4560c65d84270ef1462815182e7092022))
* **app:** the kv init example names a recipient that works as typed ([e773b24](https://github.com/this-is-tobi/rta/commit/e773b2408783bdce6e8a35131b0a7ead31c6405e))
* **app:** the untrust receipt says what is left, not a bare count ([cca57b5](https://github.com/this-is-tobi/rta/commit/cca57b53de6c0d8d58982fc0f4b3437f05c073fb))
* **config:** `plugins` is named as a block, and an unset block says so ([42ed906](https://github.com/this-is-tobi/rta/commit/42ed906d049254d537f84e57e1ee90e9057e6c49))
* **config:** a byte-order mark is not part of the file's first key ([2b8b44b](https://github.com/this-is-tobi/rta/commit/2b8b44b9f220529c7a71e863690319c2f07432fd))
* **config:** a file that does not parse is no longer told to be re-created with rta init ([236da5e](https://github.com/this-is-tobi/rta/commit/236da5e298f9d7ddcb1d6d8bb71e103da5b3e7a8))
* **config:** a file that does not parse points at rta config edit, and two lint notes say why ([1cedb1a](https://github.com/this-is-tobi/rta/commit/1cedb1a92036359bb6ef6bf0edb131c42a11da8a))
* **config:** a link in the working-directory fallback is not followed on a write ([10f0fc5](https://github.com/this-is-tobi/rta/commit/10f0fc57a0226576ce7c0ea7d7560028f1387e7a))
* **config:** a write keeps the line endings of a file that uses CRLF ([2a47d42](https://github.com/this-is-tobi/rta/commit/2a47d426b5d43f0723177d82ee6ff819486a9564))
* **config:** a write to a config that is a symlink changes the file it points to ([d645bd1](https://github.com/this-is-tobi/rta/commit/d645bd15a5c55bed17c41a6453434848a7aa335a))
* **config:** rta config get withholds the credentials rta config show withholds ([c43c5ee](https://github.com/this-is-tobi/rta/commit/c43c5eea0f77058710bef6f75ee8c2ee39691a56))
* **config:** rta config names $XDG_CONFIG_HOME as the source for any absolute value of it ([a0c5427](https://github.com/this-is-tobi/rta/commit/a0c5427a8310b82ae91f0cd8d0a70de9ea945079))
* **doctor:** a trusted plugin that failed to start has a row in the report ([4180d05](https://github.com/this-is-tobi/rta/commit/4180d05676361f0674dbd0ccadbff3d146d4269b))
* **doctor:** an empty kv store row sends a person where every kv hint does ([5b5ec90](https://github.com/this-is-tobi/rta/commit/5b5ec902bd19940dcc13d36ea78ca1becc183e5e))
* **doctor:** the locks row names a lock on every agent as such ([16af039](https://github.com/this-is-tobi/rta/commit/16af0395ea6442d8bda655d32a204d64a85331fc))
* **doctor:** the verdict is drawn by the renderer, so it fits the screen and obeys NO_COLOR ([9f15428](https://github.com/this-is-tobi/rta/commit/9f15428dc72fc17da3a6423265db978c66d644d4))
* **explain:** the suggestions stop where the likeness does ([1eafc3c](https://github.com/this-is-tobi/rta/commit/1eafc3cb7c499e31add6ae32083820c1c6bb882c))
* **format:** a window of days plus hours that overflows is refused, not wrapped ([aa7fc5e](https://github.com/this-is-tobi/rta/commit/aa7fc5efcb5ce17766699193a8a29585bff2697f))
* **git:** the detail page outside a repository says why, and the quiet tile's enter shows it ([3b59afa](https://github.com/this-is-tobi/rta/commit/3b59afa71706f1ec1898634f6eac0705f58aed9c))
* **grant:** an unknown first-party plugin target says to install it, and no other word is guessed ([a1d4d7e](https://github.com/this-is-tobi/rta/commit/a1d4d7ed003287a95cce08116802268630617ca7))
* **grant:** the breadth note names a fourth destructive capability instead of counting it ([d334db5](https://github.com/this-is-tobi/rta/commit/d334db57fb0e651a2a515e226b539fa57135ebde))
* **http:** --local-network reaches localhost and ::1, over http when the host is one's own ([91e4688](https://github.com/this-is-tobi/rta/commit/91e46889e725a48c3b00f71a35c741135007c139))
* **http:** a dash named as a body or credential file says a pipe is /dev/stdin ([b58209f](https://github.com/this-is-tobi/rta/commit/b58209f5552cc01fabd524f44931f11381b42783))
* **http:** a URL without a scheme is plain http only for localhost and addresses ([0c2bf5f](https://github.com/this-is-tobi/rta/commit/0c2bf5f77f51d6fb24c4ef4e88bc1925f2d90806))
* **init:** a machine with none of the clients it knows is told so ([1003183](https://github.com/this-is-tobi/rta/commit/1003183e8e5e59db55cab35765a4b3e7bc3127a6))
* **init:** a terminal that cannot redraw is shown what yes does before it is asked ([82b47a9](https://github.com/this-is-tobi/rta/commit/82b47a90386fc951b94f494fcbf7a53265dcefa2))
* **kv:** a re-key with no store offers the key-file store beside the passphrase one ([d5a69bf](https://github.com/this-is-tobi/rta/commit/d5a69bf63195c209263d0bb436505fa010484bd5))
* **kv:** an empty first answer for a new passphrase ends the prompt instead of asking again ([4a5c2df](https://github.com/this-is-tobi/rta/commit/4a5c2dfc1d0203dea3a567b2ab4a7f9810ee95da))
* **kv:** every hint for a missing store gives the one next step that makes it ([5594961](https://github.com/this-is-tobi/rta/commit/559496149338d10efe510e17cd1fdeaec7393431))
* **kv:** only kv.set's passphrase help speaks of a store that is not made yet ([19e3570](https://github.com/this-is-tobi/rta/commit/19e3570580b60057d9ba16f1091d49008c4c8bdc))
* **kv:** the passphrase box says that a store not made yet is locked with what is typed ([13b5799](https://github.com/this-is-tobi/rta/commit/13b5799b865f98d1bb0525e8919a07fd350c5cf8))
* **lock:** lifting the row on every agent says what was not there, and completion skips it ([a9bf1ac](https://github.com/this-is-tobi/rta/commit/a9bf1ac8ad66482fc1ec9a40c581af2395ff175b))
* **match:** a tail that is not a plural makes another word, so backup is not a slip of back ([3c96ab2](https://github.com/this-is-tobi/rta/commit/3c96ab2797f1cc9c51157849aa3df2eaa707ea81))
* **match:** a word that only begins like a name is not taken for a typo of it ([e434170](https://github.com/this-is-tobi/rta/commit/e434170334f2fea0a54f030ce52648322dfd131a))
* **mcp:** a call nobody answered is refused as unanswered, not as ungranted ([4bf669e](https://github.com/this-is-tobi/rta/commit/4bf669efd06afde8ec4b10aa988b3adedfb7a8e9))
* **mcp:** a grant past its remembered deadline is said to have ended, not to have expired ([1b8ea23](https://github.com/this-is-tobi/rta/commit/1b8ea234c2169c0929475d69c83838b8cd22fbf3))
* **mcp:** a refusal says when the grant the agent was running on has ended ([86bb037](https://github.com/this-is-tobi/rta/commit/86bb037dccc9263641eec2a199aa018bac9ea4bc))
* **mcp:** a wait that ended before its deadline is not reported as an unanswered question ([4dab374](https://github.com/this-is-tobi/rta/commit/4dab374cf643e74d21ba5640c1b2de90487b87b8))
* **mcp:** an unanswered call is never told the operator had zero seconds ([05e71d3](https://github.com/this-is-tobi/rta/commit/05e71d3e28eea3b40c391c9b347ba4ac0a572867))
* **mcp:** install does not drop the variables an operator set on a registration ([6c5008c](https://github.com/this-is-tobi/rta/commit/6c5008c434b8bf1a886f239c24d2d7aff4fe68f6))
* **mcp:** install replaces only a registration that starts rta's server ([477aeb8](https://github.com/this-is-tobi/rta/commit/477aeb8d394529341b0c61c43d26acab17a8bfef))
* **mcp:** the doorbell names the command that answers and carries no request id ([5aa1f17](https://github.com/this-is-tobi/rta/commit/5aa1f171f4c1125f4996f2c008c4b8a1a7b4a390))
* **mcp:** the record says where an approval was given instead of approved by form ([3719b81](https://github.com/this-is-tobi/rta/commit/3719b81ce54547a9318182b93b5b8244a315fe16))
* **note:** an empty list on the TUI says which key adds a note, not a capability's name ([cab3b94](https://github.com/this-is-tobi/rta/commit/cab3b9443e55bf2f87fe95f1b40aff021c3c902e))
* **note:** ids joined into one argument are told to be separate, with the call that does it ([794a7df](https://github.com/this-is-tobi/rta/commit/794a7dfd377c7183b177fa1e43ba3fdf36f2c981))
* **note:** the due-date forms fit the two lines a form gives a field's help ([c46c890](https://github.com/this-is-tobi/rta/commit/c46c890df94672b1ecd63dd535e531de37defa02))
* **plugin:** -v is not a flag a capability command has, so an input may take it ([3bdf935](https://github.com/this-is-tobi/rta/commit/3bdf935449a32aeada7c4a7183099aa5c7cc4a79))
* **plugin:** an example's text values are held to the rules a default's are ([eac7f49](https://github.com/this-is-tobi/rta/commit/eac7f4946914af4c99e555db011a578d7e554b0d))
* **plugin:** an out-of-range duration is not sent to a schema range that does not exist ([cf14e9c](https://github.com/this-is-tobi/rta/commit/cf14e9cf46794a54a70f0406bb2bcfa68737d695))
* **pluginconf:** a dotted key written flat is told to nest, not that it has no value ([f743f31](https://github.com/this-is-tobi/rta/commit/f743f31c2fdf333a1c2bc6203b0b8abc27cbebf4))
* **pluginconf:** a duration key shared by several capabilities keeps the widest of their ranges ([88b2bf9](https://github.com/this-is-tobi/rta/commit/88b2bf9e3f84d06ec79cf8eaf78c514e4caa4a4c))
* **plugindist:** a first-party plugin that is running is never told to install itself ([5b90443](https://github.com/this-is-tobi/rta/commit/5b904431c4e8228bb336b0743510369eca57de72))
* **pluginhost:** a launch the machine refused is listed with its own way out ([689ad81](https://github.com/this-is-tobi/rta/commit/689ad8189b20da4b94910f9d8c2a86d70c1fed35))
* **plugin:** text that is no duration is refused as what it is, not as text ([c06de42](https://github.com/this-is-tobi/rta/commit/c06de42a145181fdf17e88bf54fbb3a956f33468))
* **plugin:** the digits a flag hands over for a duration are named as a bare number ([87ab1c3](https://github.com/this-is-tobi/rta/commit/87ab1c36a2fe5315669e4f4d18ee5dd7a5806e21))
* **plugin:** the refusal of a reveal with no gate says what to declare and stops there ([56293ed](https://github.com/this-is-tobi/rta/commit/56293edec4083255ae912eb904fe292b39ca0bd0))
* **profile:** the badge follows what the terminal can show, as the result under it does ([73a8007](https://github.com/this-is-tobi/rta/commit/73a80072ffbffd6296e4c74127fb33ea797baf03))
* **profile:** use --for takes a day like every other window ([ab12437](https://github.com/this-is-tobi/rta/commit/ab12437f7fb2d8b6a8f3ebe963adb17f05f11517))
* **rta:** hand the plugins that failed to start to the commands that list plugins ([7af4629](https://github.com/this-is-tobi/rta/commit/7af46299d74213a52e3fc5ed3829e181fff36c48))
* **sys:** the host page and the overview's host line no longer fail over an id they never show ([12994c2](https://github.com/this-is-tobi/rta/commit/12994c266374a9f21170ac029d165108c04b2a80))
* **sys:** the note about processes ps cannot rank reads as a sentence ([4bce568](https://github.com/this-is-tobi/rta/commit/4bce568c091cb781bda156adb6572e600fd9d26a))
* **theme:** an overdue note is drawn as an error instead of with no colour at all ([df51b78](https://github.com/this-is-tobi/rta/commit/df51b785082855405647a5d915a0f96dc0327bfd))
* **tui:** a glanced table is cleaned of terminal escapes before its lines are built ([998ed39](https://github.com/this-is-tobi/rta/commit/998ed39fffa0abbde7cfa58e0a3977b1e43f24ff))
* **tui:** a glanced table keeps a cell with a line break on its own row ([a3211e0](https://github.com/this-is-tobi/rta/commit/a3211e0e5d1d23af95230a0b8847567a224e2687))
* **tui:** a glanced table keeps the columns that grade or date a row, and drops notes first ([d08a7e8](https://github.com/this-is-tobi/rta/commit/d08a7e8839a3cdec37f98d9ac8f3d2440c77c41a))
* **tui:** a note's page opens done, re-open and remove with its id as text ([9416e73](https://github.com/this-is-tobi/rta/commit/9416e736beae3171db79a6304363dc3cbcba711d))
* **tui:** a paste on the landing screen is a search ([1260d13](https://github.com/this-is-tobi/rta/commit/1260d13fd0b74bd39b089ab5d3427b32326ddd51))
* **tui:** enter allows only the call the line named, and says when it is gone or changed ([a0f85ca](https://github.com/this-is-tobi/rta/commit/a0f85cab80411124d89016e34e6a600773942689))
* **tui:** the plugin config form reads and writes a dotted key nested, as the runtime reads it ([43e4cf7](https://github.com/this-is-tobi/rta/commit/43e4cf7a62976e979e3121b2a72ae0aebc5f4d56))
* **tui:** the queue leaves w to a tile that declares it for something else ([bd234f7](https://github.com/this-is-tobi/rta/commit/bd234f7fc1c10547fa4e47dfdd98ddb63f2a3e40))


### Code Refactoring

* **app:** the client lookup answers found-or-not and the client scan sizes its list ([331378d](https://github.com/this-is-tobi/rta/commit/331378d703011288be813f68f619869de56e4700))
* **config:** parse reads configuration text the way the loader reads the file ([ffb369a](https://github.com/this-is-tobi/rta/commit/ffb369abe86c3ee463b90d2342d6c7c744653f42))
* **doctor:** drop the verdict's status, which nothing reads since the renderer draws the line ([b3fbda1](https://github.com/this-is-tobi/rta/commit/b3fbda1b8cb608fd7d932cc07e13ec87ce55876b))
* **explain:** did-you-mean asks the shared matcher ([cfe010a](https://github.com/this-is-tobi/rta/commit/cfe010af5d6e60d7602f3a512b496630cbb8717f))
* **http:** whether an [@name](https://github.com/name) is a file here is a question of its own ([83f2074](https://github.com/this-is-tobi/rta/commit/83f207457658b7a04977c9a5620a5f1af310cf6e))
* **init:** the command no longer takes a registry it does not read ([b447ebd](https://github.com/this-is-tobi/rta/commit/b447ebdae2075f180291e6116064b75b39de4fdb))
* **kv:** say why a passphrase prompt that ends unanswered is no passphrase ([e73b725](https://github.com/this-is-tobi/rta/commit/e73b7259637ba28f13f7e22afc16351eb1bcc4bb))
* **mcp:** the profile argument is explained once at the handshake, not in every tool ([c539a3d](https://github.com/this-is-tobi/rta/commit/c539a3d3b2545fb74a2889cd6245d4d1337cc1d6))
* one edit distance for every did-you-mean ([69bd930](https://github.com/this-is-tobi/rta/commit/69bd9305e3770d6c6eee26624578b048945c0914))
* **plugin:** clear the linter's findings in the duration, reveal and wording code ([f01259c](https://github.com/this-is-tobi/rta/commit/f01259c227729739c50e320f790ef1b1e5969725))
* **plugin:** remove answers to rm through the verb rule, not a hand-added alias ([95263e7](https://github.com/this-is-tobi/rta/commit/95263e707a65b40cee5b29fe41118d07fd7ac243))
* **tui:** the ranked search results are sized once instead of grown ([5c5f762](https://github.com/this-is-tobi/rta/commit/5c5f762afa2b5d68c5dce891d1ec214331dce263))
* **tui:** the search bar and the catalogue filter ask one ranking function ([cfe81a1](https://github.com/this-is-tobi/rta/commit/cfe81a1a1b95b12114e42f7f572cda6399a7278a))

## [0.35.0](https://github.com/this-is-tobi/rta/compare/v0.34.0...v0.35.0) (2026-10-04)


### ⚠ BREAKING CHANGES

* **host:** rta is no longer supported on Windows.

### Code Refactoring

* **app:** doctor, plugin dev, scaffold and the app's tests stop making room for Windows ([453db0b](https://github.com/this-is-tobi/rta/commit/453db0b5682d90080ec5c8cbb90edf25d91eed70))
* **app:** the client scan stops matching rta.exe, and a skip no platform reaches goes ([cf1e282](https://github.com/this-is-tobi/rta/commit/cf1e2826b3aa5c53de7f90b494081d80fca749c9))
* **atomicfile:** rename and open once, with no wait for a refusal that clears ([710139c](https://github.com/this-is-tobi/rta/commit/710139c871e25204223533350b03a342578686b6))
* **audit:** drop the Windows client paths and the %VAR% reference form ([324cd45](https://github.com/this-is-tobi/rta/commit/324cd45ce1060b0c9eb35f6363b367e10600bce6))
* **builtin:** drop the Windows skips, build tags and wording from the other packages ([5fc668c](https://github.com/this-is-tobi/rta/commit/5fc668c010ef755094e4f2509f1ff33d6bba6a29))
* **builtin:** fail where a pipe or a link cannot be made, and name only the slash ([587d4ac](https://github.com/this-is-tobi/rta/commit/587d4ac436b5b4c407829ca16714bbc516c01640))
* **clipboard:** put a program in its own process group and nothing else ([05c1bb3](https://github.com/this-is-tobi/rta/commit/05c1bb3543c0f68ec5bf80cfa61f8f6feae6342b))
* **filelock:** remove and break a stale lock once, with no wait for a sharing refusal ([38063a8](https://github.com/this-is-tobi/rta/commit/38063a839c05169bafabbda3a9ca2146a68eb0d4))
* **fs:** fold the platform split into stat.go and drop the build tags ([cc5683f](https://github.com/this-is-tobi/rta/commit/cc5683f828c1d279a0148990df39dd46521cc6cb))
* **git:** drop the non-unix fallbacks and the volume handling ([f1f999e](https://github.com/this-is-tobi/rta/commit/f1f999ed739cdcd7916360343ead57bc233ae8c0))
* **git:** make the named pipes and links the tests need a failure, not a skip ([2f43a54](https://github.com/this-is-tobi/rta/commit/2f43a54071a3167675d5bcff74e798f387f6db41))
* **host:** signals, process groups, forwards and terminals keep only their unix half ([e378b25](https://github.com/this-is-tobi/rta/commit/e378b25470ce94fda28da408243a482e6eab8b3f))
* **keys:** grade key file permissions without a platform carve-out ([19baa31](https://github.com/this-is-tobi/rta/commit/19baa31f519e89f250d49999fe6a5319dc36aacc))
* **kv:** drop the notepad fallback and the Windows test skips ([19ff8b7](https://github.com/this-is-tobi/rta/commit/19ff8b7b1c58600cc4737118a0f68c0faead0194))
* **kv:** drop the platform that cannot read on from the multi-line paste comment ([670c688](https://github.com/this-is-tobi/rta/commit/670c688de88c9adab6dd0b20bd6f35ea284a8fb0))
* **lockdown:** the recovery hint, two tests and three package docs name no Windows ([462e7d1](https://github.com/this-is-tobi/rta/commit/462e7d1d28687a45b6c08997275cc6cfc37a9f62))
* **mcp:** the token file, the roster and the remotes list are mode-checked unconditionally ([27700e2](https://github.com/this-is-tobi/rta/commit/27700e20b98514bfd7ed95834c065784b737f124))
* **notify:** pick the notifier by darwin against everything else ([99dd048](https://github.com/this-is-tobi/rta/commit/99dd04836f006c2e306a7e67489bad01063b97d7))
* **pathguard:** judge paths as a unix path alone, with no volumes, drives or shares ([2f195f0](https://github.com/this-is-tobi/rta/commit/2f195f08a9d57280c1a2b28e84a735e909695fd5))
* **pkg:** drop the Windows refusal and the unknown-OS fallback ([52fad77](https://github.com/this-is-tobi/rta/commit/52fad77e45e6f979652f942277363ce916d1aef5))
* **plugindist:** place an artifact with one rename and one symlink ([d3138e0](https://github.com/this-is-tobi/rta/commit/d3138e04bc0f5ba329daa524c57744bd57c8ceb6))
* **pluginhost:** one launch path for Linux and macOS ([f530c05](https://github.com/this-is-tobi/rta/commit/f530c05b04c45e1c202c87c13dcf99fd01cf1f20))
* **render:** complete a typed path at the platform separator alone ([cac9834](https://github.com/this-is-tobi/rta/commit/cac98344505d5986515dedc56822cbbf996c6c3d))
* **sdk:** read dials, certificates and ~ paths as Linux and macOS give them ([8c9323d](https://github.com/this-is-tobi/rta/commit/8c9323da458fdd0c2c24de923aa84fcb88444943))
* **sdk:** rewrap the UseVerifierSystem comment ([3a75720](https://github.com/this-is-tobi/rta/commit/3a75720bb59d5a72d0cee818b9ba0a293303603a))
* **stdio:** drop the comment clauses for a system whose terminal rta cannot set ([b843f6c](https://github.com/this-is-tobi/rta/commit/b843f6c50d090cffc3c25e9a9d71eb969e0d2f43))
* **stdio:** read a secret through the terminal's own settings on every platform ([cd28e4b](https://github.com/this-is-tobi/rta/commit/cd28e4be4885c740d68b8700dfc99d82675938de))
* **textclean:** hold a tracked file's carriage return to the same rule as a bare one ([cf5b63b](https://github.com/this-is-tobi/rta/commit/cf5b63bc8c357cf1ab8d05dc27393692a784e559))
* two comments stop describing a platform rta no longer runs on ([970c1fc](https://github.com/this-is-tobi/rta/commit/970c1fcc8d33561831e90335d4359da1df06954a))


### Dependencies

* rta is no longer built, tested or released for Windows ([7756566](https://github.com/this-is-tobi/rta/commit/7756566b07573e13eecfec5ccff97247a49db04b))
* **rta:** the binary builds only on unix, so a Windows build stops at once ([494c2ee](https://github.com/this-is-tobi/rta/commit/494c2ee82fffc42f9511a0d210622624e14c3a7c))
* **rta:** the binary names the two systems it builds on, so any other build stops at once ([f93e353](https://github.com/this-is-tobi/rta/commit/f93e35375c21bd2b843f9bd5995894e8493228e6))

## [0.34.0](https://github.com/this-is-tobi/rta/compare/v0.33.0...v0.34.0) (2026-10-04)


### ⚠ BREAKING CHANGES

* **mcp:** a request over 4 MiB sent to rta mcp serve over stdio ends the session instead of being handled, as it is refused over HTTP.
* **profile:** a profile.json written by an earlier rta carries no seal and is held shut until rta use <profile> or rta use --off writes it again.
* **mcp:** a result larger than 8 MiB over MCP is refused as core.result.toolarge instead of being returned. Start the server with --max-result <MiB> (up to 256) to allow larger ones.
* **eol:** eol.check without a cycle no longer lists every ended cycle. A pipeline that read the whole table passes `--all` (`all` over MCP).
* **fs:** the sizes and shares fs.usage reports, and the largest files of fs.tree's detail page, are disk use rather than length; pass apparent for the old figures.
* **git:** git.remotes has a Use column after URL, so Branches and Origin move one place to the right in the table, its CSV and its JSON rows.
* **fs:** fs.hash with expect fails with fs.hash.mismatch where it returned a match row reading NO; a match still returns the hash and a match row of yes.
* **gen:** a base64url token no longer ends in = padding; base64 keeps it.
* **cert:** the serial row of cert.inspect is hexadecimal where it was decimal; anything comparing it with a decimal serial has to compare the hex.

### Features

* **cert:** expiry at a terminal also takes certificate files, never over MCP ([391c34b](https://github.com/this-is-tobi/rta/commit/391c34b6f45a6bff37f18580e40c96654283e6e5))
* **eol:** check lists the supported cycles and the latest ended, `all` for every one ([41ecc2a](https://github.com/this-is-tobi/rta/commit/41ecc2a7821e1825cb106f2f1e4a13860a83a45d))
* **eol:** eol products lists the first 50 products and says how many there are ([a62253e](https://github.com/this-is-tobi/rta/commit/a62253e7e27b6ed02f4026a2eca45515ac7647cf))
* **git:** branches marks a branch checked out in another worktree ([068b114](https://github.com/this-is-tobi/rta/commit/068b1142a61431e418e09c4195a3eddbedbe7976))
* **git:** git blame shows a window of the file's lines, not only all of them ([92f6a2d](https://github.com/this-is-tobi/rta/commit/92f6a2d951b2a08229e3d59745b4d2cce079c5af))
* **git:** status pairs a staged move into one rename row, as git does ([a421099](https://github.com/this-is-tobi/rta/commit/a4210998e0509fcf3ed957752f91ebcf3c27692b))
* **http:** a bearer token or basic credential can come from a file or a pipe, not argv ([2c0becd](https://github.com/this-is-tobi/rta/commit/2c0becdd6c360e48e325b94c3f58127ff8e443f5))
* **http:** a person at the terminal may ask to reach a loopback or private address ([94fc905](https://github.com/this-is-tobi/rta/commit/94fc9059d2a150936dd96e5033960979f2cc593d))
* **mcp:** a result over 8 MiB is refused while it is received, with --max-result to raise it ([67fd828](https://github.com/this-is-tobi/rta/commit/67fd828d3136cee7e5d94930037e82e23bb070b6))
* **mcp:** a result too large for a model is cut and says so, or is refused with what to narrow ([ba78e6b](https://github.com/this-is-tobi/rta/commit/ba78e6b59953b8c7d70186746e0c017d718d2453))
* **mcp:** what is true of every tool is said once at the handshake, not in each description ([24f2cb8](https://github.com/this-is-tobi/rta/commit/24f2cb8d40938bcefdb420ccf01387f2ecf9898a))
* **sdk:** plugin.ForwardNameRefusal words the refusal seven plugins copied by hand ([63861f9](https://github.com/this-is-tobi/rta/commit/63861f9a10aa558e3627107747e92e98257a77d4))
* **sdk:** plugin.ListedName shows a listed name escaped where it does not read as itself ([0575037](https://github.com/this-is-tobi/rta/commit/057503777e21e4451d22584179334aac8ab4c31a))
* **sdk:** sdktest injects the system's verdict so CertRevoked and CertPolicyHint run on Linux CI ([3f8b7f3](https://github.com/this-is-tobi/rta/commit/3f8b7f3c2b5ffa5a7b84430b678a572de4d45bd0))


### Bug Fixes

* **agent:** an empty log says why on a screen instead of drawing twelve column headings ([73fbfa0](https://github.com/this-is-tobi/rta/commit/73fbfa0707d40ad1c57e7de89bdd4c3825407f46))
* **agent:** log --since refuses a clock reading that never happened and names one shown twice ([5cc52ee](https://github.com/this-is-tobi/rta/commit/5cc52eebcc065b313c544b3ae443bbd9cb0b8c17))
* **agent:** the overview names the command that answers a parked call, not a key ([3ffa69a](https://github.com/this-is-tobi/rta/commit/3ffa69a6a80771ef6daed9f236636e2539290914))
* **app:** a --for that rta use would drop is refused instead ([04510b8](https://github.com/this-is-tobi/rta/commit/04510b8f428be0fe022c156df3dcd9818b42ffea))
* **app:** a flag value the parser refuses is refused as an input check refuses it ([3e6d9ee](https://github.com/this-is-tobi/rta/commit/3e6d9eef106b57a63235570c38ea56efe8ccf3ce))
* **app:** a hand-written command names the argument it is missing or was given too many of ([d7c0b25](https://github.com/this-is-tobi/rta/commit/d7c0b2530cde4330bc6afa39946e6478379502c9))
* **app:** a list flag takes an argument that is not valid CSV as one value ([e574fc5](https://github.com/this-is-tobi/rta/commit/e574fc5201dbc83b496168191f883e6f7f31a014))
* **app:** a value that starts with a dash and a digit is told to follow a double dash ([80aaf9c](https://github.com/this-is-tobi/rta/commit/80aaf9c3a1b9cdbe64f33c368fbce8e8831c2dfb))
* **app:** a word at the root that is not a command says where it may live ([a108878](https://github.com/this-is-tobi/rta/commit/a1088780cdab2d8a3b514d37b4c47edac957ff06))
* **app:** a word naming a plugin waiting for approval says to trust it, not to install it ([dcb21ca](https://github.com/this-is-tobi/rta/commit/dcb21cab72f707c5d16a4ebaec6b0e9b57eecc7e))
* **app:** bare rta on a TERM=dumb terminal prints help instead of opening the TUI ([96b3cc1](https://github.com/this-is-tobi/rta/commit/96b3cc1cdf7e9f8273536bdcddbb2024f2c71649))
* **app:** bare rta over a config that does not parse does not print the parse error twice ([df994ea](https://github.com/this-is-tobi/rta/commit/df994ea4e8a90f591570ee3e97c17f8d1a1d15f0))
* **app:** explain lists what is under a plugin or an ID prefix instead of refusing it ([f9bc105](https://github.com/this-is-tobi/rta/commit/f9bc105a0ce66c1d3340d48fd613741c7947ccce))
* **app:** help for a command that does not exist is a usage error, not the root's help ([f278117](https://github.com/this-is-tobi/rta/commit/f2781172c82cd82ef2d9e20a9476b805caaea0a0))
* **app:** help joins hand-wrapped paragraphs so the renderer wraps them to the terminal ([278812e](https://github.com/this-is-tobi/rta/commit/278812ef1db92da44c49075b2e6b8c7268010169))
* **app:** the note under an install block says what the agent name is for, not an impossible state ([7462b52](https://github.com/this-is-tobi/rta/commit/7462b529f8e0c16f905f40ed825bd82cb784b23b))
* **atomicfile:** a named pipe where a state file goes is refused, not waited on for a writer ([7619d67](https://github.com/this-is-tobi/rta/commit/7619d67c1a216bd2f3a54ed11821effcb7ade5ac))
* **atomicfile:** a replace onto a directory fails at once instead of waiting out every retry ([4fb2e70](https://github.com/this-is-tobi/rta/commit/4fb2e70084ab35b6d48628450459f6f2cc0ad570))
* **atomicfile:** the record, the stores and the shortlists are opened as regular files too ([8eb5c08](https://github.com/this-is-tobi/rta/commit/8eb5c08c8335d6da3be864cc59d99926cc35ad16))
* **audit:** a kube audit against a cluster that did not answer says so, not kubectl's log line ([f11ae93](https://github.com/this-is-tobi/rta/commit/f11ae93da6e20dde1b72d95756c6f0ab64606c6e))
* **audit:** audit and net text fits the budget, and the conventions hold with no exceptions ([ce012b0](https://github.com/this-is-tobi/rta/commit/ce012b0bbd3783710eeb5114499d6cc14d97c000))
* **audit:** deps names the requirements it did not check instead of dropping them in silence ([09945eb](https://github.com/this-is-tobi/rta/commit/09945ebd5c9803deffafb0a79b73910cc3a14772))
* **audit:** deps reads a wildcard pin as a range and === as the pin it is ([6fc2969](https://github.com/this-is-tobi/rta/commit/6fc2969438a8ba64049a3356757b7ffdf455271c))
* **audit:** mail does not say a domain with no MX records receives no mail ([7317676](https://github.com/this-is-tobi/rta/commit/731767632c1d8dca29d689d22b895e4340dd2e28))
* **audit:** mail does not warn a domain with a null MX about MTA-STS ([1b5ae6f](https://github.com/this-is-tobi/rta/commit/1b5ae6f29607712a89c3c91661437bd1934e52d0))
* **audit:** web fails a certificate that is not valid yet instead of grading it ok ([7df16ce](https://github.com/this-is-tobi/rta/commit/7df16ce050f65b3d56453460e892552255dce272))
* **cert:** a certificate that is not valid yet is said to be, not graded ok ([728eeb3](https://github.com/this-is-tobi/rta/commit/728eeb3cfcc6dc87ae217febde85eb766821ef6b))
* **cert:** a certificate with no common name is named in a chain by what it does have ([1c4db24](https://github.com/this-is-tobi/rta/commit/1c4db247d701e73a27bb769886fb15bff6ed044e))
* **cert:** a DER certificate file is read, not refused as holding no certificate ([3e0243e](https://github.com/this-is-tobi/rta/commit/3e0243e90080d58991f5f17d92d52dd89b32098b))
* **cert:** a hint to cert.expiry names the tool over MCP and the command at a terminal ([fa84777](https://github.com/this-is-tobi/rta/commit/fa84777999c950d8b8133ea350b89b87c844ae26))
* **cert:** a mistyped certificate path says there is no such file ([f3e85d7](https://github.com/this-is-tobi/rta/commit/f3e85d7ad29f9be5d49bfc4d4db558a39c80b7dd))
* **cert:** a path that names no file is refused as a path, not dialled as a host ([b83b6bf](https://github.com/this-is-tobi/rta/commit/b83b6bfd26fbf2ceb67968a120ac84656b77c2e0))
* **cert:** an https:// URL is the host it names, as pasted from a browser ([181b399](https://github.com/this-is-tobi/rta/commit/181b399b7974fe745c2542d7c568a1d4b1a1da28))
* **cert:** cert_inspect, cert_chain and cert_pem say first-hand that over MCP they read a file ([5d4fec6](https://github.com/this-is-tobi/rta/commit/5d4fec63395dad04665575ddfb320ae3c3659201))
* **cert:** expiry grades the chain, so an intermediate ending first decides the row ([daebcd8](https://github.com/this-is-tobi/rta/commit/daebcd882c113696dc4feb115955e05f805e9174))
* **cert:** expiry says what it does, not that its reasoning is net.probe's ([aa722d2](https://github.com/this-is-tobi/rta/commit/aa722d2ca1522e1ea1d2cbf553275e45ab182c9e))
* **cert:** inspect lists the IP, email and URI names a certificate answers to ([326dfdd](https://github.com/this-is-tobi/rta/commit/326dfddd1496182764668a1c1c31acd27589dbaf))
* **cert:** inspect names the key a certificate certifies, by type and size ([755eb33](https://github.com/this-is-tobi/rta/commit/755eb335d5b62920385249eee849572dbba9ec29))
* **cert:** inspect says what a certificate is for: CA or not, key usage, extended key usage ([be68865](https://github.com/this-is-tobi/rta/commit/be68865b506b3c836702d79fe3ed49292635f0f3))
* **cert:** inspect shows the serial in hex, as every tool that lists one spells it ([628f6f9](https://github.com/this-is-tobi/rta/commit/628f6f9629bdea8c29449ff7ce0d27ab6491b080))
* **cert:** over MCP a certificate file the server cannot open is not said to be missing ([a37fc67](https://github.com/this-is-tobi/rta/commit/a37fc670b72eafd978876ccf186311ff7e4e6cfc))
* **cert:** over MCP the cert tools say they read a file, and cert.tls says it always refuses ([5d6b0b9](https://github.com/this-is-tobi/rta/commit/5d6b0b9ff8f9afa7378f478dcbf13a64fbe47fd7))
* **cert:** pem --out naming a directory says it is one, not the rename it failed on ([b8c0b24](https://github.com/this-is-tobi/rta/commit/b8c0b245e38d3f3b1f6c9c43a8b5087b42cef981))
* **cert:** the target's help says a host is dialled from a terminal only ([3f7fbea](https://github.com/this-is-tobi/rta/commit/3f7fbeaf8db04d6df4c804e1095cc7c3841cbbfd))
* **cert:** time left is counted down to the second, not stopped at the hour ([dcaeef4](https://github.com/this-is-tobi/rta/commit/dcaeef479ff2f226d1ab6bcb53faa128b09f5723))
* **cli:** a flag the command line cannot leave out is drawn as required, not as optional ([bae3c06](https://github.com/this-is-tobi/rta/commit/bae3c066513356cf33c7a8412d77867561151413))
* **cli:** a flag the environment fills is drawn as optional, not as required ([a016292](https://github.com/this-is-tobi/rta/commit/a01629281066da4d30fa5b42dc4334831c54dbf0))
* **codec:** a refused base64 value says what is wrong with it, not Go's offset into another dialect ([c03b61d](https://github.com/this-is-tobi/rta/commit/c03b61d6203929285f37880023159be21a46aadc))
* **codec:** a refused hex value names the group and the character, not Go's package ([64d9672](https://github.com/this-is-tobi/rta/commit/64d96723e4a0e7dabf466db75a73401febabebcd))
* **codec:** codec and debug text stops at what an agent can use, and --help says a pipe is read ([23e9aec](https://github.com/this-is-tobi/rta/commit/23e9aecd4dfe2cc1569c30e5a757347c042b0305))
* **config:** the file's header names no command and warns that comments do not survive ([f3e3dc9](https://github.com/this-is-tobi/rta/commit/f3e3dc9e1ed770156c0f15bc46a72120f217b616))
* **config:** the files an operator owns are opened without waiting, so a planted pipe holds nothing ([a15c179](https://github.com/this-is-tobi/rta/commit/a15c179a9555af07f1224d306263adcbef0132b0))
* **config:** the schema names the theme colours instead of sending an editor to a command ([19340a6](https://github.com/this-is-tobi/rta/commit/19340a645affec2c6a5d5d14dc26315cb142c67a))
* **debug:** ansi names a sequence by its prefix, intermediate and sub-parameters, not its final ([0bdd021](https://github.com/this-is-tobi/rta/commit/0bdd02157779d4a1d63c997753fe39fe0eaa916f))
* **debug:** ansi names the OSC commands that ask the terminal a question or tell a shell something ([df422d9](https://github.com/this-is-tobi/rta/commit/df422d92df4cf2376119230edbe7997cdc8d6b3e))
* **debug:** ansi reads an escape character written out as the character, and says it did ([450e99d](https://github.com/this-is-tobi/rta/commit/450e99d3ce48f20e0e10d4feb5d9f5c98ae113de))
* **eol:** check takes the version running for the cycle it belongs to ([3a8d911](https://github.com/this-is-tobi/rta/commit/3a8d91133eb042a4914f50eb05e5809ac024230e))
* **eol:** the day a release ends reads today, not "0d ago", and the last hour counts in minutes ([0f98a53](https://github.com/this-is-tobi/rta/commit/0f98a53995283c42ccfb0b5e5fee5d01569fdbf5))
* **explain:** the card says a grant names one of a list input's values, not "one targets" ([4a5213c](https://github.com/this-is-tobi/rta/commit/4a5213c481bfa947068a24f0dab0c8ca93732933))
* **findings:** an audit's rows reach a model with each detail whole, not clipped to a screen line ([220ecc7](https://github.com/this-is-tobi/rta/commit/220ecc78db97f7ae310379cc01ce3b4317588d19))
* **format:** a distance that rounds up to the next unit's whole is counted in that unit ([cb18513](https://github.com/this-is-tobi/rta/commit/cb18513b292464fcbaaa6990e19a895aa6500071))
* **format:** a size that one decimal rounds up to the next unit is counted in that unit ([c28db9e](https://github.com/this-is-tobi/rta/commit/c28db9e5662cab5df33f06ce6ca3cab9e9d34e3e))
* **fs:** a checksum that is not the file's is an error, and one of the wrong length is refused ([4996ea1](https://github.com/this-is-tobi/rta/commit/4996ea1f4546ab707360a27e55fd5ac5c0eda948))
* **fs:** a file name with a control character is shown escaped, not cleaned into another name ([7c1a0fd](https://github.com/this-is-tobi/rta/commit/7c1a0fd7b3b7af4d6fdcaafd1790c67a99e0cdf8))
* **fs:** usage counts the disk a file takes, and a file with several names once ([32ba724](https://github.com/this-is-tobi/rta/commit/32ba7242bf3b174b456ea17199ac8e6c7e308cc1))
* **gen:** a base64url token is unpadded ([0fcd77c](https://github.com/this-is-tobi/rta/commit/0fcd77c09a0ab1d41ac5ecaaf0c852b1ad6e84b8))
* **git:** a diff of a revision that matches nothing says where the existing ones are listed ([6a6e102](https://github.com/this-is-tobi/rta/commit/6a6e102e5cd27f3fd432b5f8f2e03296d3efae0b))
* **git:** a directory outside every repository is named whole, and one that is missing is said to be ([5400ae9](https://github.com/this-is-tobi/rta/commit/5400ae95edc83e8fee57e613997adbac5edb71c3))
* **git:** a path with a control character in its name is named, and the way out said ([0cf3ea1](https://github.com/this-is-tobi/rta/commit/0cf3ea1d0bc31a92bbb902404e575db7c08d75f6))
* **git:** a root the server cannot read hands its fix on as the operator's, not as a flag to type ([f415a88](https://github.com/this-is-tobi/rta/commit/f415a88e2566a51bff74d057ba11e95320d802d2))
* **git:** a submodule with a change inside it is listed as modified, as git lists it ([76c1e2e](https://github.com/this-is-tobi/rta/commit/76c1e2e3a7a50aaa9664f3e982d13a612442e78a))
* **git:** blame of a directory says it is one, not that the file was not found ([36516fc](https://github.com/this-is-tobi/rta/commit/36516fc16a0ed82dd0a2c34a6bba77294ffe50ae))
* **git:** diff of a merge commit says it is against the first parent ([5a35805](https://github.com/this-is-tobi/rta/commit/5a35805ff3828b9f1dcf6a87638a6d7e70b36cb6))
* **git:** diff of a revision that names no commit says what is wrong with the revision ([430e31c](https://github.com/this-is-tobi/rta/commit/430e31ca7618839278bb0a66666f93c3f534022b))
* **git:** diff of an empty file added or removed is its header alone, as git writes it ([3aaa7af](https://github.com/this-is-tobi/rta/commit/3aaa7af28f37c1c7fe752acf20ce6180904b5e87))
* **git:** diff shows a change of mode and a file added empty, which status already lists ([c19c004](https://github.com/this-is-tobi/rta/commit/c19c00472af2856b84b755fbb69c6e747b071656))
* **git:** git tools describe what an agent gets, not what git does, in 30% fewer bytes ([07c0c7e](https://github.com/this-is-tobi/rta/commit/07c0c7eadc45a37970a3e6552118d9adfd343f1a))
* **git:** git.hooks does not tell an MCP caller where the operator's own core.hooksPath points ([77b9d62](https://github.com/this-is-tobi/rta/commit/77b9d6264b3e2c2edcd9d49cf8de558b22ee667c))
* **git:** hooks lists what git would run before what it passes over ([1c6d79a](https://github.com/this-is-tobi/rta/commit/1c6d79aed5a1986c0b82aa722bbff407a44868be))
* **git:** log takes a directory for file, as git log -- &lt;path&gt; does ([f665393](https://github.com/this-is-tobi/rta/commit/f665393a908d1a2f73b36c036649e2480d5d886c))
* **git:** remotes says which URL git fetches from and which it pushes to ([ddf34b1](https://github.com/this-is-tobi/rta/commit/ddf34b11cdd056ae5ebbb5f70c87f389c42587dd))
* **git:** status lists the paths a merge left unresolved as unmerged, not as edits ([e591815](https://github.com/this-is-tobi/rta/commit/e591815cf8f44426222a32fe89a8d8b3334d27ae))
* **git:** status shows a path added with -N as new and unstaged, as git does ([a4a64b4](https://github.com/this-is-tobi/rta/commit/a4a64b4a581514dc0df53e7eadb4d7cff874df54))
* **git:** the overview says when it could not read the working tree ([71cfb40](https://github.com/this-is-tobi/rta/commit/71cfb40f6e80869f8cc94362e0a777bf920385b1))
* **git:** the repository's own root is a directory for file, not a path outside itself ([092f187](https://github.com/this-is-tobi/rta/commit/092f187a68913fcae82d5859d806f9831d86ed79))
* **grant:** a rate longer than a grant lives names the longest as 24h, not 24h0m0s ([0d3c361](https://github.com/this-is-tobi/rta/commit/0d3c361ccf7de6b68c0aee5c2b080f9268f3736f))
* **grant:** a refusal naming several records hands on a command for each, not the first ([be51d0a](https://github.com/this-is-tobi/rta/commit/be51d0a6ccf4f5e1d33e3d7cbdde771f6e7d29fa))
* **grant:** a revoke narrowed to an agent or a connection that matches nothing says so ([fbf72bd](https://github.com/this-is-tobi/rta/commit/fbf72bdade6c0d42fcdcc1b0844a039ce2afc06b))
* **grant:** a ttl that is no duration is refused without Go's sentence, and 1d says what to write ([0a2acac](https://github.com/this-is-tobi/rta/commit/0a2acac17f5210f43ffc0614035aca5705c3ed9c))
* **grant:** the refusal to guess whom a grant is for names the agents the log has seen ([15e9549](https://github.com/this-is-tobi/rta/commit/15e9549644e95dde23278ce13a0ae57cb2e2778f))
* **guard:** a roster too large for the guard to read back is refused before it is written ([6edc3a6](https://github.com/this-is-tobi/rta/commit/6edc3a6148d504c2e9c7925e1af4d8fbf961d757))
* **http:** a certificate that did not verify points at the one the server presented ([ecddc02](https://github.com/this-is-tobi/rta/commit/ecddc02ef62a3ddfe66492d02280c1e92bc8b3e9))
* **http:** a header whose value has commas is one header on the command line and in the form ([ac03fec](https://github.com/this-is-tobi/rta/commit/ac03fec39ec763da4c7a11cbf17fbe721cc270a8))
* **http:** a URL whose scheme the client does not speak is not blamed on the network ([efbd81a](https://github.com/this-is-tobi/rta/commit/efbd81a2732ffcb6d9fe33e584ac09d93b183e51))
* **http:** an address typed as the host is refused as itself, not as a name that resolved ([6c9454f](https://github.com/this-is-tobi/rta/commit/6c9454f653e9406257f2aca184a95ee9b55277e0))
* **http:** http_status says it looks at no URL, and which tool reports a live one's status ([ce0aa91](https://github.com/this-is-tobi/rta/commit/ce0aa913200600cc7e20cd2933214dcd823e48b7))
* **http:** the hint follows how far the request got, not one line for every failure ([d5ffa00](https://github.com/this-is-tobi/rta/commit/d5ffa0078486e6f0d729bbc0b549e14c34f07fd5))
* **init:** the dashboard tile choices are cut to the form's width instead of wrapped ([9ed9179](https://github.com/this-is-tobi/rta/commit/9ed917999488f81305f08aaa96a7262e97f5bcd2))
* **keys:** a key is refused a missing directory before the words are asked for ([b53ca2c](https://github.com/this-is-tobi/rta/commit/b53ca2c4dbdf5ede8f99827c209d5e528c173c12))
* **keys:** a public key given to backup is told to be the public half, not "no key found" ([d743ef9](https://github.com/this-is-tobi/rta/commit/d743ef9705df48824571d535e2fbebb76392f786))
* **keys:** keys.backup no longer cites capabilities that were never written ([937fa41](https://github.com/this-is-tobi/rta/commit/937fa415a851c2f674034ba6f4799e5155edd222))
* **kv:** kv and keys text names only inputs an agent can give, and fits the budget ([f15da44](https://github.com/this-is-tobi/rta/commit/f15da4457a6a44d89ca22b5c55dce45a5dfec08d))
* **kv:** the hint for a missing entry hands on the listing as the operator's to run ([321aa64](https://github.com/this-is-tobi/rta/commit/321aa64f6d43940ef40b53ef8a2ac2f05eafd084))
* **lockdown:** a credential lock refused for its name points at the agent log, not the ledger ([536b718](https://github.com/this-is-tobi/rta/commit/536b7187bdf1ab653a4e0c77c79e7ceb93b521a9))
* **lockdown:** a server with no verified locks refuses every call while the lock file is unverified ([990411e](https://github.com/this-is-tobi/rta/commit/990411e19c4f73c4cd10366072c8dccc0c182b74))
* **lockdown:** the lock held for a principal is a field of its own, not a By nobody may spell ([0796e14](https://github.com/this-is-tobi/rta/commit/0796e146d3cc93843e12d861d4f00ae7ade64069))
* **mcp:** a call that needs a grant is refused while the record is unwritable, not run unrecorded ([b475412](https://github.com/this-is-tobi/rta/commit/b475412786ed19147d99fe4b4972414445e1c639))
* **mcp:** a config that will not read keeps the profiles the server started with, not none ([d22977c](https://github.com/this-is-tobi/rta/commit/d22977cb24f747ffb692e741c6badfa323ef7558))
* **mcp:** a credential in a URL or a header is masked in the record and in the errors an agent reads ([b3a778e](https://github.com/this-is-tobi/rta/commit/b3a778ee93a91bf8e76c2708c3b55b31adb3fb0b))
* **mcp:** a description naming another capability says what its tool is called ([eeb06be](https://github.com/this-is-tobi/rta/commit/eeb06be991d23b9453870d637ead49af06cace8a))
* **mcp:** a loop of calls that need no grant is held to a rate the record can keep up with ([41501cc](https://github.com/this-is-tobi/rta/commit/41501ccaab18bbc94ddf8ef394abe5a81482a658))
* **mcp:** a refusal for a value of the wrong type says what the input takes, not only its type ([52ca6af](https://github.com/this-is-tobi/rta/commit/52ca6af2dc9643b774cff9d9550f7e3e8f52a0ae))
* **mcp:** a result does not tell an agent where rta keeps its stores any more than an error does ([ba66852](https://github.com/this-is-tobi/rta/commit/ba66852d0ba5cf99c95c6f30ee8ddffca9fe7659))
* **mcp:** a result is sent once, not again as structured content ([bd8921e](https://github.com/this-is-tobi/rta/commit/bd8921eedede15a763cfb1ffbe0425d33c4fdc22))
* **mcp:** a server whose config never read refuses what a profile could govern, not runs it ([f60a38c](https://github.com/this-is-tobi/rta/commit/f60a38c498b6aa9bc397686651852f7e6afe8f56))
* **mcp:** a stdio request over the size the listener allows ends the session, not read whole ([11f50ff](https://github.com/this-is-tobi/rta/commit/11f50ffa05a370ea19124a0750955afbf613cfe1))
* **mcp:** an argument written snake_case is told the kebab-case name it is a spelling of ([0b82484](https://github.com/this-is-tobi/rta/commit/0b82484967a427256c3b573f0d76c07559322b00))
* **mcp:** an error does not tell an agent where rta keeps its stores, grants and record ([2381f88](https://github.com/this-is-tobi/rta/commit/2381f88f895e79a9f3c7fb89853920c12ef4324b))
* **mcp:** an input only the operator sets is refused to a caller like any name the tool lacks ([95262f9](https://github.com/this-is-tobi/rta/commit/95262f92147c7df83e6672d736848220f40d48dc))
* **mcp:** an unknown client is answered with the clients that exist ([daa693c](https://github.com/this-is-tobi/rta/commit/daa693ca0dc69549569bc89f9d69e1b536f9a80d))
* **mcp:** descriptions stop restating their summary and telling a story a model cannot act on ([94cc660](https://github.com/this-is-tobi/rta/commit/94cc660dbe740765cd27bbb30b24cdb4dfd04076))
* **mcp:** descriptions stop sending a model to surfaces and capabilities it does not have ([fd352e7](https://github.com/this-is-tobi/rta/commit/fd352e7f4d384f85cfdc9bf308498ceb23790616))
* **mcp:** four descriptions that grew past the budget are cut back to it ([41b5019](https://github.com/this-is-tobi/rta/commit/41b501981e766b5788e16bc0ec7deac3e4b93e9e))
* **mcp:** installing into a client that already holds rta says so, not what to add again ([0dcbbcc](https://github.com/this-is-tobi/rta/commit/0dcbbccb56dee38bac2542f5b53cd73fcce1a423))
* **mcp:** readiness asks whether the record takes an append, the question a gated call is asked ([7fe8976](https://github.com/this-is-tobi/rta/commit/7fe8976881ed31e36da85dc28ac817902e400526))
* **mcp:** stopping a stdio server cancels the calls in flight and waits ten seconds for the rest ([40c7fcd](https://github.com/this-is-tobi/rta/commit/40c7fcdf199e03f5dbc4295356c171fd63184445))
* **mcp:** the handshake says a table's total counts rows the list did not send ([75627aa](https://github.com/this-is-tobi/rta/commit/75627aa56aa680436d74f3142aea39d8b0d0b147))
* **mcp:** the open readiness probe names the data directory by what it is, not by its path ([baef1d2](https://github.com/this-is-tobi/rta/commit/baef1d20832f8ab09874f57d14eea0c3c428e7e5))
* **mcp:** the server is titled RTA, as the docs title the project ([ed69822](https://github.com/this-is-tobi/rta/commit/ed698221877756d0d5ba5b50a05546f859bc0c2a))
* **net:** a host that does not resolve is not blamed on its port ([ed427c9](https://github.com/this-is-tobi/rta/commit/ed427c9ed0b5e22642d5cd8714d5d58d4372bdc0))
* **net:** a port range typed backwards is told so, not called out of bounds ([0999baa](https://github.com/this-is-tobi/rta/commit/0999baac05d6f4689b894a6f85aaf90a697f330e))
* **net:** a scan of a host that does not resolve is told so, not drawn as a column of closed ([27fc635](https://github.com/this-is-tobi/rta/commit/27fc63531b365551939d5739ab2d40573c32ede6))
* **net:** hosts add takes names with the shape of a hostname, not any text without white space ([fa8286f](https://github.com/this-is-tobi/rta/commit/fa8286fa2ace83be21e27c72797b22242143b8a7))
* **net:** net_probe says it sends nothing, not that it listens ([98bf1ff](https://github.com/this-is-tobi/rta/commit/98bf1ff918f8ceb2ad0ed6a38d8b2e1c5f3192a0))
* **net:** trace names the next step when a host does not resolve, as ping does ([ff96520](https://github.com/this-is-tobi/rta/commit/ff96520b6df3e7936aec233baded9439b42591ce))
* **note:** a tag given twice is one tag, and a note is counted once for it ([aaf8460](https://github.com/this-is-tobi/rta/commit/aaf8460785257e46767f683e5ee7862f8d96d2c5))
* **operator:** the refusals and advice that name the record call it the record, not an audit trail ([e2ddcf3](https://github.com/this-is-tobi/rta/commit/e2ddcf38f3d387ccbc447519f867d41beec198ae))
* **paths:** a stranded directory another account made is refused to a reader, not only a writer ([eca0b1c](https://github.com/this-is-tobi/rta/commit/eca0b1c0d63c5932e03a47c4c13f39243da00980))
* **plugin:** "up to date" names the index update that could change it ([2cc13ee](https://github.com/this-is-tobi/rta/commit/2cc13ee6ab65ecb621dade55320af7215764aff7))
* **plugin:** `plugin new` refuses a name a plugin on this machine already answers to ([742669e](https://github.com/this-is-tobi/rta/commit/742669e86a07456ac6623650f35d552f5c75d3fe))
* **plugin:** a name where the plugin binary is wanted says what is wanted ([f3a08b0](https://github.com/this-is-tobi/rta/commit/f3a08b0caf872135c75c04128c1c2b1947e1b1e7))
* **plugin:** an install spec that is no name is quoted as typed and says what to do ([8d55414](https://github.com/this-is-tobi/rta/commit/8d55414f4fdf1ad56abb972fbe802091e48ff8be))
* **plugin:** an upgrade names the profiles it left stale and the command that repins them ([8c44a4b](https://github.com/this-is-tobi/rta/commit/8c44a4bffde3691f48d2429af40b3b25421b936d))
* **pluginhost:** a launched plugin keeps TEMP and TMP, TMPDIR's Windows spelling ([a7dd58b](https://github.com/this-is-tobi/rta/commit/a7dd58b4e4085fee3bee46eaa423b7cbe9022405))
* **pluginhost:** a line of a plugin's last words that was cut says so ([b5245bf](https://github.com/this-is-tobi/rta/commit/b5245bf497abfd55dfb6577345f841ce8223d51d))
* **pluginhost:** a named pipe with the execute bit is refused, not waited on for a writer ([a6b746e](https://github.com/this-is-tobi/rta/commit/a6b746e094e783151016d9693f24110657a2b33c))
* **pluginhost:** a plugin on $PATH runs from the copy whose digest was checked, not from its name ([58c4fbf](https://github.com/this-is-tobi/rta/commit/58c4fbf7fcc3729bda82a7f70171b878e75c75c1))
* **plugin:** install, upgrade, remove and the index commands complete the names they take ([f14235b](https://github.com/this-is-tobi/rta/commit/f14235b4476421bf527a3cf3e8a6c7e4306e524a))
* **plugin:** removing a name nothing manages says so before asking for consent ([562bd36](https://github.com/this-is-tobi/rta/commit/562bd3614df46d7bcd4d3e179884e38b178ff215))
* **plugin:** the install report says where a plugin's keys go in a sentence ([8557fb9](https://github.com/this-is-tobi/rta/commit/8557fb9704cf1f30c42683e6c76d43bfd3376ce9))
* **plugin:** the install report sends a plugin with no config keys to its call, not to the config ([da9933e](https://github.com/this-is-tobi/rta/commit/da9933ee15f470a86499660a85bfd4c7c4197baa))
* **policy:** policy require reads the policy file without waiting on a pipe put in its place ([365348a](https://github.com/this-is-tobi/rta/commit/365348af1d516d34d5f365ca95ce8bcb17afea9e))
* **profile:** a labeled instance is asked for a secrets mapping, not for a variable it never reads ([dea3b9a](https://github.com/this-is-tobi/rta/commit/dea3b9ad39ce3ee99e45b767051df0f72f8fa430))
* **profile:** a selection file that does not verify holds every profile shut, not off ([2d1d222](https://github.com/this-is-tobi/rta/commit/2d1d2228690a66ecfe40e1c4e36a74834f3d41c9))
* **profile:** a stale or short pin names the command that repins every profile ([b7be3ff](https://github.com/this-is-tobi/rta/commit/b7be3ff1a030080f76b453481d11a39de608ad7d))
* **recent:** a header that carries a credential is not remembered for completion ([0937842](https://github.com/this-is-tobi/rta/commit/0937842fa9dfcfdb185cc42b083663a55d62b43e))
* **recent:** a header with commas in its value is remembered whole, not as its halves ([5aae462](https://github.com/this-is-tobi/rta/commit/5aae462f1e32bf2a71797a0b0f72ad294f53f75c))
* **recent:** a URL with a credential in it is not remembered for completion ([e6137e3](https://github.com/this-is-tobi/rta/commit/e6137e39dd16b72788d80f8ee34dc458a71e0cdd))
* **render:** a table too wide for its terminal is arranged by rta, not left to lipgloss ([53649f4](https://github.com/this-is-tobi/rta/commit/53649f4b00f4eabb4828f931b331443c15d2d538))
* **render:** a value with no room beside its key goes under it instead of past the edge ([3da02b8](https://github.com/this-is-tobi/rta/commit/3da02b8920001d594c752c7b03089956409197d2))
* **render:** csv leaves a lone dash, a number and a refspec as they are, guards what can run ([f4fc386](https://github.com/this-is-tobi/rta/commit/f4fc38676228043e6354dcb1f6b6d669993f2486))
* **theme:** ok, warn and error text reads on a light terminal as well as a dark one ([edac300](https://github.com/this-is-tobi/rta/commit/edac3003db369406da88c7ddb7939894f105dabe))
* **time:** a clock reading shown twice names the other instant beside the answer ([001cffa](https://github.com/this-is-tobi/rta/commit/001cffa125bb4c3991af0fd278852bbfe459d385))
* **time:** a time the clock skipped is refused, not moved an hour and answered as the one typed ([2fa3ef7](https://github.com/this-is-tobi/rta/commit/2fa3ef767f7f60d336569e1feff29ea6309f0809))
* **time:** the short ISO spelling 2026-09-04T12:30 is read like the space form beside it ([23d71f3](https://github.com/this-is-tobi/rta/commit/23d71f3750b574572d04ba60954f8fd7f801e4db))
* **tui:** a dashboard with no tiles says how to get them back ([035b695](https://github.com/this-is-tobi/rta/commit/035b695b7c80e9a2c7cb3eedc9232614720616d1))
* **tui:** a footer notice that reports a failure wears a cross, not the success check mark ([929ba82](https://github.com/this-is-tobi/rta/commit/929ba8211ebe77e51a8c5dcc556685927b9361cb))
* **tui:** a footer that drops keys keeps "? help", the key that lists them ([5386336](https://github.com/this-is-tobi/rta/commit/538633688c4ac227c7413edc0b09953314b50673))
* **tui:** a narrow footer keeps how to leave, the key that lists the rest and a flash ([25c44c3](https://github.com/this-is-tobi/rta/commit/25c44c3709b8ea7fba8f753726749cc17f162471))
* **tui:** a narrow result keeps its "partial" warning and drops the counts beside it ([4f6a6d9](https://github.com/this-is-tobi/rta/commit/4f6a6d9d92470b8a6a7d7b4eeed3cfb3f6f8c334))
* **tui:** an empty profiles pane offers only to make one and to leave ([57fd584](https://github.com/this-is-tobi/rta/commit/57fd5847ac8c36c6db14e9450beef37fac7f59ce))
* **tui:** an environment holding no plugin offers only to add one and to leave ([7014103](https://github.com/this-is-tobi/rta/commit/70141037cdd0873016ebaae46ce2ba2f466ad69f))
* **tui:** clicking a tile while the search box is open spends the query ([b509fe1](https://github.com/this-is-tobi/rta/commit/b509fe10149195d573532fcf8426ce9a559de785))
* **tui:** copying a view as JSON reaches the system clipboard, and says so only when it did ([b692e8c](https://github.com/this-is-tobi/rta/commit/b692e8c8b3d992116fc295f51fcfd8cd31a275af))
* **tui:** filtering the catalogue puts the cursor on the first match ([90edd47](https://github.com/this-is-tobi/rta/commit/90edd47054997142bba5fba2039ed6264cfbdd56))
* **tui:** saving a new profile puts the cursor on it ([6a331e9](https://github.com/this-is-tobi/rta/commit/6a331e91a1d7367aed022ceaf4fd64f9bf8292cb))
* **tui:** the arrows on the profiles panes are labelled select, as on every other list ([ac40f68](https://github.com/this-is-tobi/rta/commit/ac40f681fc54042dd69e1996da2288689485a955))
* **tui:** the bar over the catalogue's filter box names the keys the box answers ([2791a42](https://github.com/this-is-tobi/rta/commit/2791a420fb8c700c658a6a48067afecce2e92f58))
* **tui:** the catalogue is sized to its footer after every message, so a hint is not cut off ([f750262](https://github.com/this-is-tobi/rta/commit/f7502622f0852e53ea6e985aa9e8e2ae3d847dcb))
* **tui:** the catalogue's filter ranks like the dashboard's search, not on scattered letters ([26cc767](https://github.com/this-is-tobi/rta/commit/26cc767babb855555b384246ba2bbe614e41418c))
* **tui:** the catalogue's list follows the footer it is drawn with, so a flash cannot cut the bar ([f5a7c26](https://github.com/this-is-tobi/rta/commit/f5a7c26c41b968a6cd40de9c243758da8e819ab0))
* **tui:** the dashboard's footer stays on a terminal ten or eleven rows high ([ab5b6d6](https://github.com/this-is-tobi/rta/commit/ab5b6d6c5008c71f667138fa35f9cded995c5304))
* **tui:** the help overlay says how to close it in its border, where a short terminal cannot cut it ([1f5d5b8](https://github.com/this-is-tobi/rta/commit/1f5d5b856a008ac0580e882245d8553166bff59e))
* **tui:** the key overlay does not list the space bar's second name as a blank ([83c248d](https://github.com/this-is-tobi/rta/commit/83c248d8c165d66f531c47a7534f83659b98b654))
* **tui:** the profile editor refuses a bad name or colour at the box, and keeps the form ([e832036](https://github.com/this-is-tobi/rta/commit/e832036cc5b30fde22f2a814ea84b381282b49c7))
* **tui:** the search box's footer offers the keys the box answers, not the dashboard's ([8ae4f24](https://github.com/this-is-tobi/rta/commit/8ae4f244487775430157028dcf7cf87f6afbf354))
* **tui:** the selected tile is drawn in heavy lines on a terminal that shows no colour ([ede56eb](https://github.com/this-is-tobi/rta/commit/ede56ebffe07122d199a97829e1b16ce89f95889))
* **tui:** the theme editor drops its swatch strip before it cuts off the box being typed into ([2c45e8e](https://github.com/this-is-tobi/rta/commit/2c45e8eb18b948711cdac7f4c079568cc6e8137d))
* **tui:** the theme editor's swatch strip wraps by swatch and name, never between them ([0659268](https://github.com/this-is-tobi/rta/commit/065926805b8c516d9fd4eb48d985883fa13c0273))
* **tunnel:** a cluster that did not answer is told as that, not as kubectl's klog line ([d85bf33](https://github.com/this-is-tobi/rta/commit/d85bf33d56cb5c4cc0b607a2c39d46d30fd9d940))
* **tunnel:** a port-forward does not outlive a server that was killed, where the platform can say ([e68d877](https://github.com/this-is-tobi/rta/commit/e68d8777ab18b0ec4b36934b7087a6b16bbaa3d4))
* **tunnel:** a refused kube context is named, not only the profile that used it ([b4c99b8](https://github.com/this-is-tobi/rta/commit/b4c99b880e461b0e0b162bb280e745dec6206477))


### Performance Improvements

* **agentlog:** the last hour is read from the end of the record, not by parsing the whole segment ([5c34712](https://github.com/this-is-tobi/rta/commit/5c347122ed6cfe38982a94cb7098652f795c1f30))
* **agent:** the metrics count the record as they read it instead of holding all of it ([6428cb6](https://github.com/this-is-tobi/rta/commit/6428cb655e98aa6fb8c51c06a438fdc695abcea1))
* **app:** the command tree is built from the config main already read, not from a second parse ([c7d2770](https://github.com/this-is-tobi/rta/commit/c7d2770b502f3945d83f00aa253b59dd674cee05))
* **operator:** the dummy key for an unknown fingerprint is a constant, not made at every start ([ff92004](https://github.com/this-is-tobi/rta/commit/ff9200492fb7b1716e530ff22fe73899bc772002))
* **plugindist:** the two {0,127} patterns compile when first checked, not at every start ([49f2748](https://github.com/this-is-tobi/rta/commit/49f2748494d60d18658fdd8bd1a869c0bbe9b416))
* **pluginhost:** the deny set is resolved when a plugin is first launched, not before the sweep ([fa8e194](https://github.com/this-is-tobi/rta/commit/fa8e1945877858b7f2b11a3c184565f5f956d280))

## [0.33.0](https://github.com/this-is-tobi/rta/compare/v0.32.0...v0.33.0) (2026-10-02)


### ⚠ BREAKING CHANGES

* **profile:** beside a profile's kube: or ssh: forward, a CA input the forward leaves unread, such as --sslrootcert or mysql's --ca-file, is refused rather than accepted and ignored.
* **profile:** beside a profile's kube: or ssh: forward, a TLS input asking for TLS, such as --sslmode require or --tls, is refused rather than connecting directly to the configured or default host; give the host and port as well to connect directly.
* **tui:** a TUI list box reads a double quote that opens an element as CSV does. Text with such a quote left open, or with text after its closing quote, is refused, and "x" is the element x rather than the text with its quotes.

### Features

* **plugin:** a certificate macOS refuses for its validity period has a hint naming Apple's limit ([f3f0be1](https://github.com/this-is-tobi/rta/commit/f3f0be1700721d0aa19dbf67de8fdf97a4ee0629))
* **plugin:** the SDK names where a call reached and reads a certificate's names and plain HTTP ([073c450](https://github.com/this-is-tobi/rta/commit/073c45051aef2a0921b886bc3c096b1f4f34f429))
* **plugin:** the system's verdict that a certificate is revoked is read by CertRevoked ([2260e4b](https://github.com/this-is-tobi/rta/commit/2260e4b04f49a8a1b6619d144ee5055b1e02c935))


### Bug Fixes

* **audit:** a lockfile the bounds withhold is named as withheld, not taken for one not there ([9dab5f3](https://github.com/this-is-tobi/rta/commit/9dab5f34b832b7f74b23b682780beed4dc87035d))
* **cert:** a chain macOS refuses for its validity period says the rule and its fix ([154d913](https://github.com/this-is-tobi/rta/commit/154d913f73e7af8065e5d77bb9b8165e4b7cec9d))
* **cert:** a target the bounds refuse is refused as they refuse it, and not dialled as a host ([f66f965](https://github.com/this-is-tobi/rta/commit/f66f96514dca783fa1706b77b0ec4aa8fcd8fdc0))
* **clipboard:** a program that fails is reported by its own error, not as timed out ([ab7a37a](https://github.com/this-is-tobi/rta/commit/ab7a37a7b2e4d18339df796f2ec76389288f8449))
* **doctor:** a profile problem said once names the entries it is about, as the profile's page does ([6d5b62c](https://github.com/this-is-tobi/rta/commit/6d5b62ca7e33069c165752198a5851d52d8469c6))
* **git:** a file git opens under a root is refused as rta's own state by its identity ([0df4974](https://github.com/this-is-tobi/rta/commit/0df49743603b48b04ea58f0ff962d95df1c5d52f))
* **git:** a file the repository's filesystem opened is judged by its own Stat, not its name ([ffe4542](https://github.com/this-is-tobi/rta/commit/ffe4542328378fe0ff29847db072aec50679850f))
* **git:** a name git walks on Windows is taken apart at either slash, as Windows opens it ([b020fd2](https://github.com/this-is-tobi/rta/commit/b020fd262043165c135db9153877878dc95b22d4))
* **git:** a root that cannot be listed is named, and a repository under a root inside it is served ([ad25b8a](https://github.com/this-is-tobi/rta/commit/ad25b8aea01a134bc07e77a4cd0b7816c76457fc))
* **grant:** an expired grant is not written back, and a store too big to read is refused ([1169443](https://github.com/this-is-tobi/rta/commit/116944332a87dc871d2c59beed28db75bf133845))
* **http:** a request macOS refuses for its certificate's validity period says the rule ([71a020a](https://github.com/this-is-tobi/rta/commit/71a020a3a93499b6f9db7500c238e3cede8e4a48))
* **mcp:** a server says once at start which root it cannot read, and how to make it readable ([76d3b7e](https://github.com/this-is-tobi/rta/commit/76d3b7e3528ae830599aeef66890cad75b3e743b))
* **net:** a hosts file or resolv.conf the bounds refuse is refused as they refuse it ([627bb2e](https://github.com/this-is-tobi/rta/commit/627bb2e7f0de3c8c772c56676ecf1e26d9110dd5))
* **pathguard:** a link's target on Windows is taken apart at either slash, as git's walk takes it ([2a5ad4a](https://github.com/this-is-tobi/rta/commit/2a5ad4a7e457ba4efff82841cede2b468e9d678a))
* **pathguard:** a path is opened from the deepest root holding it, an outer one only if that fails ([af72247](https://github.com/this-is-tobi/rta/commit/af72247fc214e214325f84586b28cdd8313f118e))
* **pathguard:** rta's own state is refused by its files' identity as well as by their names ([4ef4e16](https://github.com/this-is-tobi/rta/commit/4ef4e16c6eda1839f8c7d6cea4f41a3dab9e99af))
* **paths:** a machine with no home keeps its state in a private directory, not the current one ([3ee1914](https://github.com/this-is-tobi/rta/commit/3ee1914d4c9144a83972aae427fca08c484bead2))
* **plugin:** a dial's questions answer no error a server that was reached gave, whatever its words ([6e57edd](https://github.com/this-is-tobi/rta/commit/6e57edd35d39f92d380b089c177a87c8c23df090))
* **pluginhost:** a call that raced its plugin's death reports the death, not a transport failure ([d559a8b](https://github.com/this-is-tobi/rta/commit/d559a8b9015ad9f5f3b4be35948f2cf542450409))
* **pluginhost:** a failed launch stops waiting on a descendant that holds the plugin's output ([78b6d5d](https://github.com/this-is-tobi/rta/commit/78b6d5dd3eb6df82d88f3c342c1d5fc0979e9781))
* **pluginhost:** a plugin that exits before its handshake is said to have, with its last lines ([7b9df54](https://github.com/this-is-tobi/rta/commit/7b9df541c7e326ba6b7a1670dc8500a582f12075))
* **pluginhost:** a plugin that prints in place of its handshake is said to have, in rta's words ([addec73](https://github.com/this-is-tobi/rta/commit/addec73ce48b4ea49a9001c2c95c8788a0576357))
* **pluginhost:** a start that failed is reaped and collected before rta says how the plugin ended ([d2c0928](https://github.com/this-is-tobi/rta/commit/d2c09285e85c9aae0504f5bd22af8f0613f81ab2))
* **plugin:** on Windows ExpandHome reads ~\ as the home directory, as it reads ~/ ([43087c8](https://github.com/this-is-tobi/rta/commit/43087c80fbdb69e943f5c8145a20a918fe17ac43))
* **profile:** a CA given on a call that goes through a forward is refused, not left unread ([1a54a89](https://github.com/this-is-tobi/rta/commit/1a54a89f336e946936dbc90620be45c3970e0782))
* **profile:** a TLS switch beside a forward names no server, and one asking for TLS is refused ([307a9ea](https://github.com/this-is-tobi/rta/commit/307a9ea5b67f2b9e81621ba0f37b5b3528aa236a))
* **tui:** a fetch lands in a completing field through the form, never by clearing its function ([a53166a](https://github.com/this-is-tobi/rta/commit/a53166a9fe593d14c102a161dc6ae6e7c95ca9ca))
* **tui:** a form settles every command to its answer and leaves alone only a clock ([163a9a1](https://github.com/this-is-tobi/rta/commit/163a9a1a9d618be93d50dd5943210a4f0e491519))
* **tui:** a list box reads the list flag's grammar, so an element may hold a comma or edge spaces ([b648e19](https://github.com/this-is-tobi/rta/commit/b648e19fb485550081b0f3d14e9e454be804c4b6))
* **tunnel:** a deadline spent before kubectl or ssh starts is the timeout, not a failure to start ([6693482](https://github.com/this-is-tobi/rta/commit/66934821fb4f43485ff2492492ed7645547e8301))
* **tunnel:** a forward or ssh child that ignores SIGTERM is killed when Close gives up waiting ([0b28ac5](https://github.com/this-is-tobi/rta/commit/0b28ac5f640e85600ebc57acc73fb1ef62f9acfb))
* **tunnel:** a secret read that outlasts its deadline is the timeout, not an unreadable secret ([7884663](https://github.com/this-is-tobi/rta/commit/7884663006f1f9eeeaa1425a23051973256c1ddf))
* **tunnel:** an exit rta's own kill caused is the timeout, before the wait's context hears of it ([716838f](https://github.com/this-is-tobi/rta/commit/716838f351b509177f4a0cc99e35b2273e7a17fd))

## [0.32.0](https://github.com/this-is-tobi/rta/compare/v0.31.0...v0.32.0) (2026-09-29)


### ⚠ BREAKING CHANGES

* **git:** a repository whose extensions.relativeWorktrees is a number git does not read, such as 08 or 3g, is refused as git refuses it.
* **git:** git.remotes, git.branches and git.overview refuse a repository whose config sets a remote's url, pushurl, fetch or other string key, a branch's remote, pushRemote or merge, a url.<base>.insteadOf or remote.pushDefault with no value at all, a fetch or push refspec git cannot parse, or a remote's boolean to a value git does not take, as git refuses to run with it.
* **git:** over MCP a file of git config inside the server's roots, the operator's own among them, is held to what the repository's config is held to, so an include there of a file outside the roots is not followed, a hasconfig condition there matches the repository's own remotes alone, and a core.excludesFile there naming a file outside the roots is not applied. A config file reached through a link inside the roots that leads out of them is not read over MCP.
* **fs:** under an MCP root, fs.tree and fs.usage name rta's data directory and a configuration file of its as withheld, where they listed what the directory holds and sized both.
* **mcp:** over MCP, audit.deps no longer reads a lockfile its scan reaches through a link that leads out of the roots, and a path under a directory the server may search but not list is refused as unreadable, since each directory on the way down from the root is opened.
* **git:** git.remotes rows carry a fourth column, Origin, and git.remotes is refused where a file of config git reads cannot be read, as git refuses to run with one.
* **pluginhost:** a plugin's socket sits one directory deeper in TMPDIR, so a TMPDIR longer than 66 bytes on macOS or 70 on Linux no longer leaves room for its path; up to 86 and 90 did before.
* **git:** git.hooks refuses a core.hooksPath under git's install prefix or under the home of a user it cannot look up, where it listed the directory of that name in the working tree.
* **git:** a config whose includes git refuses to run with (a cycle, an include past ten deep, a file that cannot be read or is not config, a relative include in the environment, or a remote URL in a file an includeIf includes beside a hasconfig condition) is now refused by every capability that reads the config, as git refuses it, and so over MCP is one including a file the path gate refuses other than as outside the roots. git.config rows carry a fourth column, Origin.

### Features

* **plugin:** a failed connection is read by the error the system gave, not the OpError around it ([5118446](https://github.com/this-is-tobi/rta/commit/5118446090d0cdde0d64fbbf4fc4f951d7eb1f3f))
* **plugin:** a hint for an untrusted certificate names the CA file and says it replaces the checks ([ee16212](https://github.com/this-is-tobi/rta/commit/ee16212b7065a36332f9749c59f103de03c62a55))
* **plugin:** a request says which profile it came through and the kind of forward opened on it ([6655156](https://github.com/this-is-tobi/rta/commit/6655156e7ce514711e7ae4b3e5c2b8d2a81504cc))
* **plugin:** an input a caller gives is named with its value as Call spells that argument ([798905b](https://github.com/this-is-tobi/rta/commit/798905bab7d41c701e406f7b319bc1758d7fef67))
* **plugin:** the SDK names a connection setting per surface, to an agent as the operator's ([f7e7bf6](https://github.com/this-is-tobi/rta/commit/f7e7bf602398dd1845b3efe4134fb78a422727db))
* **profile:** profile show takes an instance reference and shows that one connection ([3456c90](https://github.com/this-is-tobi/rta/commit/3456c904a0835be3329d7ee321f8e69c81764a6e))
* **sdktest:** an input the source gives through InputTo is one an agent gives as an argument ([1f17ac5](https://github.com/this-is-tobi/rta/commit/1f17ac515e86127902e88dfe9ce49c387cfefce2))
* **sdktest:** the suite reads a plugin's own source with WithSource, as each plugin's copy did ([31bf406](https://github.com/this-is-tobi/rta/commit/31bf406672ff991d6c6f63d7b0074de59648cd8b))


### Bug Fixes

* **doctor:** each sentence doctor and the plugin notice build on a count agrees with it ([3d94aaf](https://github.com/this-is-tobi/rta/commit/3d94aafa7015ea50439784cdaeb02b89ba669cc3))
* **doctor:** the sandbox row counts its paths and directories in the number they come in ([a0689a1](https://github.com/this-is-tobi/rta/commit/a0689a125ce30bbf9dbca4af3e1b1554258a4f91))
* **fs:** tree and usage say what a path that is not a directory is, not that it is a file ([576fe42](https://github.com/this-is-tobi/rta/commit/576fe42dda8d759c9303859cc2519261bdffc3b3))
* **fs:** tree and usage walk from the directory they opened, and stop at rta's own state ([c69196e](https://github.com/this-is-tobi/rta/commit/c69196e4243218de02f5be66939e47d2c9fffa75))
* **git:** a boolean in git's config is read as git reads its number, in hex and octal too ([de425a9](https://github.com/this-is-tobi/rta/commit/de425a9e69d84611ae9fff1ff8bad5ccf538cdc4))
* **git:** a branch that tracks another branch of the repository is counted against it ([12cd612](https://github.com/this-is-tobi/rta/commit/12cd6125142c2c7a03cb45b6e855681cbf4b810c))
* **git:** a branch whose section names a remote and no merge tracks nothing, as git reads it ([4b59b52](https://github.com/this-is-tobi/rta/commit/4b59b52d84f03eed2430737ab24356ea6b7f5599))
* **git:** a branch's upstream at a remote is found through its fetch refspec, as git finds it ([637ef77](https://github.com/this-is-tobi/rta/commit/637ef7781b8f687134dec7745a7dc68d0a4b7fc3))
* **git:** a config key naming a credential anywhere in its name has its value masked ([e0fea47](https://github.com/this-is-tobi/rta/commit/e0fea479723ef453639fccb6fd25636b6778073d))
* **git:** a core.hooksPath or core.excludesFile under ~user is that user's home, as git reads it ([905fd40](https://github.com/this-is-tobi/rta/commit/905fd40358667ccc54777244f73cf249206f94c0))
* **git:** a file git's config includes is read as git reads it, and shown where it may be ([d312472](https://github.com/this-is-tobi/rta/commit/d312472dab817951b1c1eca2084c7988daa5d90b))
* **git:** a remote and what a branch tracks are read from every file of config git reads ([2c3d180](https://github.com/this-is-tobi/rta/commit/2c3d1807be8f36ddcb9caab7df6cb06a1da61c04))
* **git:** a remote or branch key git refuses to run with, set with no value, is refused ([7f3a48f](https://github.com/this-is-tobi/rta/commit/7f3a48f700bf4713c68d797937478a3ee10cfa6f))
* **git:** a repository opens where go-git refuses its branch or remote config and git reads it ([4c1a4a5](https://github.com/this-is-tobi/rta/commit/4c1a4a566f99519b3846497dfa326e31adbcdd52))
* **git:** an excludes file linked out of its directory is read through the link, as git reads it ([6f04cf8](https://github.com/this-is-tobi/rta/commit/6f04cf802629c02a93d5efd660456ce9e9e10333))
* **git:** over MCP a directory is opened as a root only if it is one, never waited on ([1ea6556](https://github.com/this-is-tobi/rta/commit/1ea655672a9d489329d065c673463edf74eb1e4d))
* **git:** over MCP a file of config inside the roots is held to what the repository's config is ([c382c9e](https://github.com/this-is-tobi/rta/commit/c382c9e3247c630c8d61e84dca1da030dc1a66d1))
* **git:** over MCP a gitdir: condition is matched against what the gate judged ([ca6eb03](https://github.com/this-is-tobi/rta/commit/ca6eb037ac1a29fcdced9ee6c31235c616acb666))
* **git:** over MCP a hasconfig condition in the repository matches the repository's remotes alone ([3794be6](https://github.com/this-is-tobi/rta/commit/3794be61ab43b19cd5c41c9cb79da157f9baf2a5))
* **git:** over MCP a repository is read through its directories held open beneath the roots ([97dbb01](https://github.com/this-is-tobi/rta/commit/97dbb01275b89941b15f703d1817fa7cbdfa06d7))
* **git:** over MCP an include and an excludes file the gate judged are read beneath the roots ([3c2338f](https://github.com/this-is-tobi/rta/commit/3c2338f39cec8f3fc75ad26467d12b04e3648a31))
* **git:** over MCP an include the repository makes of a file outside the roots is never opened ([f81fe51](https://github.com/this-is-tobi/rta/commit/f81fe5170448f54b6398d661ba88af123da7c577))
* **git:** over MCP git.hooks lists the hooks directory from the root it lies under, held open ([b773482](https://github.com/this-is-tobi/rta/commit/b773482daf84d60a152d0dffd181c4720626b3c3))
* **git:** over MCP the diff and the status read the working tree from the directory held open ([0b10259](https://github.com/this-is-tobi/rta/commit/0b10259baa7df5da06e04ade85da9070b9e05a35))
* **git:** over MCP the root a relative config path lies under is found from the working directory ([2c37c48](https://github.com/this-is-tobi/rta/commit/2c37c48c30dbc8bd50b222087ad431a5d87858c9))
* **git:** over MCP the walk to a repository looks at each directory from the root it lies under ([b28e49c](https://github.com/this-is-tobi/rta/commit/b28e49c2fad24aed3df6567a965665cb0cb5a687))
* **git:** the overview says an upstream this repository has no ref for is gone, not up to date ([5e29343](https://github.com/this-is-tobi/rta/commit/5e29343901365b7abb163175241bcc86ced3238a))
* **http:** the header input's help reads 'Key: Value' on every surface, without curl's -H ([015d282](https://github.com/this-is-tobi/rta/commit/015d282094e397c8536121ba8eba130f6fde9b39))
* **mcp:** a built-in opens a caller's path from its root, not by the name the gate judged ([e106507](https://github.com/this-is-tobi/rta/commit/e1065079edfd3ee390eff3e2339d376dca50c95c))
* **pathguard:** a link it cannot follow is judged by where it points, not where it sits ([1cfd3ba](https://github.com/this-is-tobi/rta/commit/1cfd3ba2a591ad7321626000fb602586aae6eccb))
* **pathin:** a named pipe put where a walk opens a directory is refused rather than waited on ([d43dceb](https://github.com/this-is-tobi/rta/commit/d43dceb21dc62ab181e62aef373959aacfa03699))
* **plugin:** a built-in's failure with no code or message reaches every surface coded and worded ([a4da709](https://github.com/this-is-tobi/rta/commit/a4da70940595e4becb21dca8822f42c36d03c3ac))
* **plugin:** a forced exit under plugin dev names the command it ran, in the format that asked ([efa5cc3](https://github.com/this-is-tobi/rta/commit/efa5cc3f5ea1fd444b0816b908fb0be00e1530b4))
* **plugin:** a list a call gives is the flag once per element, and the box's comma-separated text ([cfe4c6a](https://github.com/this-is-tobi/rta/commit/cfe4c6aeab1ac68f3d525aa041a7fe61b5ffffa8))
* **plugin:** a load problem keeps its hint, and one every plugin meets is said once ([d05ee97](https://github.com/this-is-tobi/rta/commit/d05ee9784af27c4725d83803ee44699590d22111))
* **plugin:** a nil *view.Error returned as a handler's error is a success, not an empty failure ([cfe5ef9](https://github.com/this-is-tobi/rta/commit/cfe5ef94b9530290ea31ac7ee76fe24447a6b560))
* **plugin:** a plugin failure with no code and no message is named, not shown as a bare ERROR ([43e2123](https://github.com/this-is-tobi/rta/commit/43e2123a8bbddb8273f31e5adc3287947b7d3435))
* **plugin:** a plugin load problem reaches the terminal with what it acts on removed ([8b68582](https://github.com/this-is-tobi/rta/commit/8b68582fc87828afc062aa3b7d8f1c7a3a60ee66))
* **plugin:** a value a call gives by its place that opens on a dash follows --, after every flag ([9121fde](https://github.com/this-is-tobi/rta/commit/9121fde05fdbe5d6f79060862d01980c624b33e8))
* **plugin:** an index add clones beside the attached ones and renames the clone in once checked ([32226f3](https://github.com/this-is-tobi/rta/commit/32226f31771e5fe76845a5f34f17349549dd063b))
* **pluginhost:** a plugin's socket is made in a private directory rta removes with the process ([f6e5433](https://github.com/this-is-tobi/rta/commit/f6e543386aebbda6333db6a73f99639488a91abf))
* **pluginhost:** a plugin's stderr is read by rta and not by go-plugin, whose parser panicked on it ([972748e](https://github.com/this-is-tobi/rta/commit/972748e4f20f114774118f34384ba6b960804fff))
* **pluginhost:** a plugin's stderr reaches no terminal, and its last words end rta's report ([dc0553a](https://github.com/this-is-tobi/rta/commit/dc0553ac2777b541505eb2003fa0dc49655fad8a))
* **pluginhost:** a TMPDIR too long for a plugin's socket is refused by name, with the length to use ([2083ba4](https://github.com/this-is-tobi/rta/commit/2083ba440be9e60abd16d5258ab3d8c9174fefa1))
* **plugin:** install, manifest and upgrade pass a launch's coded refusal on as itself, hint included ([09f4531](https://github.com/this-is-tobi/rta/commit/09f453139c639a5b88496a7363385f1f37503eb2))
* **plugin:** only the system's "certificate is not trusted" is read as an untrusted certificate ([97c505a](https://github.com/this-is-tobi/rta/commit/97c505ac4a5736a164d050bda5049c77563dc1bf))
* **plugin:** plugin dev draws a refusal from the command after -- in the format it asked for ([fba2964](https://github.com/this-is-tobi/rta/commit/fba2964e872ff02d21ecb9da1a8f5b4b92d6e90a))
* **plugin:** plugin dev hands the command after -- the context a signal cancels ([31f129e](https://github.com/this-is-tobi/rta/commit/31f129ec3be111f01aedee7f544d1b70fc8ea40c))
* **plugin:** plugin dev passes a launch's coded refusal on as itself, hint included ([bad6ade](https://github.com/this-is-tobi/rta/commit/bad6ade136a4869397daf20195a4f82027b5bf1b))
* **plugin:** plugin dev's confinement line counts the paths its sandbox denies ([b4c4c56](https://github.com/this-is-tobi/rta/commit/b4c4c568c32bfaeeca7db4ea30e4ae712a8112fb))
* **profile:** profile show says a problem once, under every entry it is about ([31202ab](https://github.com/this-is-tobi/rta/commit/31202ab327c2b5633cad05c9a8b6ef3796c95d14))
* **sdk:** a handler's failure with no code or message leaves the plugin coded and worded ([52281d0](https://github.com/this-is-tobi/rta/commit/52281d08206e7e73016ba563986b0472b8cd809c))
* **sdktest:** the verbs rule counts the words it names as a sentence does, one verb or two verbs ([4264d28](https://github.com/this-is-tobi/rta/commit/4264d28ae492b5124393f09587d714fc5eb7d103))


### Code Refactoring

* **app:** doctor and the index hint take their words from format.Plural, and pick is gone ([ce19719](https://github.com/this-is-tobi/rta/commit/ce19719a987a287c0b3f6e713b3d878c9d4feaea))
* **pluginhost:** a host takes no standard error, since nothing of a plugin's is written there ([c6b3b49](https://github.com/this-is-tobi/rta/commit/c6b3b494a7a14fb805b0fbc8b77ff7902d3213de))

## [0.31.0](https://github.com/this-is-tobi/rta/compare/v0.30.0...v0.31.0) (2026-09-28)


### ⚠ BREAKING CHANGES

* **git:** every git capability refuses a repository whose config sets extensions.compatObjectFormat more than once, where it answered.
* **git:** every git capability refuses a repository whose extensions.compatObjectFormat names the format its objects are already named in, where it answered.
* **git:** the capabilities that read objects refuse a repository whose config sets a format version and extensions.partialClone to nothing, where they answered from the objects it held.
* **git:** the capabilities that read objects refuse a repository whose config sets remote.<name>.partialCloneFilter, where they answered from the objects it held.
* **git:** git.log, git.diff, git.status and the other capabilities that read objects refuse a repository that a promisor set in the operator's config or in git's environment makes a partial clone, and refuse to answer with git.config.unreadable where a file of that config cannot be read, where they answered from the objects held.
* **sdk:** sdktest.Check's spelling rule, and spelling.Find, now hold -o, -y and -h in declared text and sentences the way they hold --output, --yes and --help. A plugin whose text names one of them for rta's command line fails the rule until it is reworded or waived with sdktest.Skip.

### Features

* **sdk:** the speller holds the host's short switches, -o, -y and -h, as it holds their long ones ([f3b94c7](https://github.com/this-is-tobi/rta/commit/f3b94c7fd6e659422f8e61850d2163b2693c1d03))


### Bug Fixes

* **agent:** agent pending --server says how many requests it kept off the queue in words that agree ([9675d2c](https://github.com/this-is-tobi/rta/commit/9675d2c4880e8c844f18d1c8c2e94cd6e0fa96d2))
* **examples:** hello.languages says how it renders without a flag only a terminal has ([a9c71dd](https://github.com/this-is-tobi/rta/commit/a9c71dd59ace98df57d751206b5e6ac8e9c22198))
* **git:** a compatObjectFormat equal to the object format is refused, as git cannot open it ([e5a5442](https://github.com/this-is-tobi/rta/commit/e5a5442236429842d509669fb81dbe69ac11733a))
* **git:** a format extension set on two lines is judged by its last line, as git reads it ([3e1cd00](https://github.com/this-is-tobi/rta/commit/3e1cd002e425bae263f5a7c7339caa83b704d9df))
* **git:** a hook git cannot exec, a directory or a pipe at its name, is listed as fails ([8281d2d](https://github.com/this-is-tobi/rta/commit/8281d2d0a461d61445d663d401a6c99cf3695af2))
* **git:** a hook's status is what access(2) answers, as git asks it, not its execute bits ([a354b4b](https://github.com/this-is-tobi/rta/commit/a354b4be77b07eac1b4e87751230af68cfd14fa7))
* **git:** a partialCloneFilter set for a remote makes a partial clone, as git reads it ([8d1349a](https://github.com/this-is-tobi/rta/commit/8d1349a7dbde3bac685d9549f3e41e27f7d6bce0))
* **git:** a promisor is read from every config git reads, not the repository's alone ([855ce11](https://github.com/this-is-tobi/rta/commit/855ce11afaa8414dd1f1e11ecfcf227979d1968f))
* **git:** extensions.compatObjectFormat set more than once is refused, as git refuses it ([3923c5c](https://github.com/this-is-tobi/rta/commit/3923c5c7a0e1ab4e44c87dfa252487217a5de194))
* **git:** extensions.partialClone set to nothing makes a partial clone, as git reads it ([160d9ff](https://github.com/this-is-tobi/rta/commit/160d9ff98307271660e5f27b1b36c024467eb3d2))
* **kv:** what kv says of a key names it as the prompt does, with hidden characters spelled out ([eb8844a](https://github.com/this-is-tobi/rta/commit/eb8844a683c6ae8acc9f86bd01d5fee9eeaaf4cc))
* **plugin:** a call handed to an agent never spells a value that is not UTF-8 as another value ([bc54458](https://github.com/this-is-tobi/rta/commit/bc544588a30a6c5b2e88f74cc168e7c58d312c16))
* **plugin:** a forced exit during plugin dev removes the build it made, unless --keep asked for it ([ad8bd0c](https://github.com/this-is-tobi/rta/commit/ad8bd0c04836710c81a0e04f0b9eb2ae0be010e7))
* **plugin:** an index remove detaches the clone in one rename before removing any of it ([b629d92](https://github.com/this-is-tobi/rta/commit/b629d92da51623d3a0cf5d6d246ac4f5eea3a9a5))
* **plugin:** plugin dev --keep says on standard error where it left the build ([33e472b](https://github.com/this-is-tobi/rta/commit/33e472be4a8dcb648b4ab4dd3265245a2f8daeca))
* **tui:** the row actions on grant list act on its table when roles in force lead the roster ([c562a55](https://github.com/this-is-tobi/rta/commit/c562a55db67bc70f358e89e1fc4053c6df9d555f))


### Code Refactoring

* **mcp:** the records a ledger row keeps are named as the ones its call names ([1ce9c8d](https://github.com/this-is-tobi/rta/commit/1ce9c8d92266a1ec7521b34d3386e93a47c4d00c))

## [0.30.0](https://github.com/this-is-tobi/rta/compare/v0.29.0...v0.30.0) (2026-09-28)


### ⚠ BREAKING CHANGES

* **audit:** audit web refuses a host with white space around it, one holding a character that draws as nothing, or one that is not ASCII, with audit.web.badhost, and audit mail a domain with white space around it or inside what it names with audit.mail.baddomain, where each audited the value without it or the name IDNA mapped it to.
* **tui:** n on a row of grant list --server opens nothing, where it opened a renew of this machine's grants matching the row.
* **grant:** x on a row of grant list --server refuses with grant.remote.exact when the server runs an rta that does not know --exact, where it took back every grant on the row's target and agent the other cells matched.
* **grant:** grant list --server shows an Artifact column after Capability when a grant's plugin build does not answer on the server, and on every roster read from a server that sends no verdict, as one older than this does.
* **grant:** agent allow --ttl on a call naming a record that is only white space releases the call and issues no grant, and the operator channel's grant.issue refuses such a grant with grant.scope.blank.
* **sdktest:** sdktest.Check fails a plugin whose declared text spells a flag, an rta command line in a code span, or one naming one of its capabilities or its namespace. Name an input as `limit` and a capability by its ID, word anything surface-specific at run time through req.Surface(), or waive the text with sdktest.Skip(sdktest.RuleSpelling, id, why).
* **git:** the capabilities that read objects refuse a partial clone as git.objects.partial, including a blob-less one whose history git.log listed.
* **git:** git.hooks refuses a repository whose last core.hooksPath has no value, and lists the top of the filesystem where it is set to nothing, where it listed another directory's hooks.
* **git:** git.status, git.diff without --commit and git.overview are refused as git.status.timeout where reading the working tree takes more than two seconds; they answered however long it took.

### Features

* **grant:** a remote roster marks each grant's plugin build as the server judges it ([b70650d](https://github.com/this-is-tobi/rta/commit/b70650d3a121ed774cf8db0f267a072ce62623ca))
* **grant:** grant revoke and renew take --exact, and x and n on a roster row act on its grant ([7a14caf](https://github.com/this-is-tobi/rta/commit/7a14caf5dedbfad4d78169a0d607a8ad6d1b5a58))
* **sdktest:** the suite holds what a plugin declares to spell no flag or command line of its own ([c1eb3ce](https://github.com/this-is-tobi/rta/commit/c1eb3ce756dd4b4833833b09b3e113913735a0c6))
* **sdk:** the spelling guard is exported as pkg/sdk/spelling, and rta's own tests run on it ([f65633f](https://github.com/this-is-tobi/rta/commit/f65633ff890c923165a5510cd6d3b64e5a6f8310))
* **view:** a warning beside a whole answer is advisory, and the TUI heads partial only a gap ([bdedd8e](https://github.com/this-is-tobi/rta/commit/bdedd8e668dee1c446ad843a092e62b7becf028a))


### Bug Fixes

* **agent:** rta_grants_active leaves out a grant bound to a plugin build that no longer answers ([32c9b39](https://github.com/this-is-tobi/rta/commit/32c9b39267555949a372e3cf55dc2e88e4638231))
* **audit:** audit web and audit mail refuse a host or domain with white space around it ([bb78472](https://github.com/this-is-tobi/rta/commit/bb7847234c8099ff365e0471c6f9159b2347ac19))
* **git:** a core.excludesFile with no value is named as not applied, as git runs with none ([955438a](https://github.com/this-is-tobi/rta/commit/955438a3e89d5604e3fabe8cd81c5d91500fcbfd))
* **git:** a file a status opened is read no further once the call's two seconds have run out ([37caaee](https://github.com/this-is-tobi/rta/commit/37caaee7f4c7ef7917de219c29ba7350c42b6427))
* **git:** a partial clone is refused up front to the capabilities that read its objects ([19ac9ac](https://github.com/this-is-tobi/rta/commit/19ac9aca66054a98dc7e53effa19196bab1d0f0d))
* **git:** a repository's format is decided as git decides it, and config and hooks read any ([2203338](https://github.com/this-is-tobi/rta/commit/2203338a6e9e1a7efc63d82901428313c131c400))
* **git:** a status ignores what git ignores, matching each pattern with git's own matcher ([f655d1e](https://github.com/this-is-tobi/rta/commit/f655d1e92f2fbc70842f522dbe4dab91fbf44e78))
* **git:** a working tree's status is read for two seconds a call, and refused past them ([4a5192c](https://github.com/this-is-tobi/rta/commit/4a5192c9f85477a9512962a0ee1df2936663f099))
* **git:** config.worktree is read only where the config sets a format version, as git reads it ([6c39a6c](https://github.com/this-is-tobi/rta/commit/6c39a6cc37b026df46869ced8a11630ba50bd4d0))
* **git:** git diff over MCP shows a link's text only when it names places under the roots ([0dafb1d](https://github.com/this-is-tobi/rta/commit/0dafb1d1be1714a238c2026837ccc988ccc8f8fe))
* **git:** git.hooks judges a hook that is a symbolic link by what it leads to, as git does ([8e1815a](https://github.com/this-is-tobi/rta/commit/8e1815a54c7b9d5aeeadc1cb5c9a178c14c0d2d3))
* **git:** git.hooks reads core.hooksPath set to nothing, or with no value, as git reads it ([4893e27](https://github.com/this-is-tobi/rta/commit/4893e27ffa8776d4fa453abc1c3ca21ff232143f))
* **git:** the null device is read as an empty config and an empty excludes file, as git reads it ([d23af2a](https://github.com/this-is-tobi/rta/commit/d23af2af0a7ef70f5b015e8052ef4ef549695c0a))
* **glyph:** the Khitan Small Script filler, which fonts that cover it draw as nothing, is unseen ([563d638](https://github.com/this-is-tobi/rta/commit/563d638a049157a3d1b3059bd6844d4fd90ca6c3))
* **grant:** a remote revoke hands on the revoke of the grant still covering it with its server ([c562b7b](https://github.com/this-is-tobi/rta/commit/c562b7b58cd96dde1888e7301b1e1159c495f780))
* **grant:** a revoke by agent, profile or role alone that matches nothing says what it named ([ec2f664](https://github.com/this-is-tobi/rta/commit/ec2f66478bfcc042e8270a91bd2c6f60eee006ac))
* **grant:** after an exact revoke, the grant still covering its target is named exactly ([aa6f354](https://github.com/this-is-tobi/rta/commit/aa6f35480cf8145b1eb68df5e5872d112754af8a))
* **grant:** no path issues a grant on a record of white space, and no refusal offers one ([df72510](https://github.com/this-is-tobi/rta/commit/df7251041720690a5b34dd677751c82a749659b9))
* **grant:** the note on suppressed grants names a policy file only when it knows one ([2a6fd8b](https://github.com/this-is-tobi/rta/commit/2a6fd8bc9dd5361fdc0007d2a6afa62fa56bd204))
* **grant:** the roster's warnings are advisory, so grant list is never headed partial for them ([280535a](https://github.com/this-is-tobi/rta/commit/280535ac539204613a8af9513d43647046934e5e))
* **keys:** keys restore refuses seed words pasted one to a line, leaving none for the shell ([4a6edb0](https://github.com/this-is-tobi/rta/commit/4a6edb0f76fb5e6bf4ea9b29df40a5b720d656f1))
* **kv:** a value pasted at kv set's prompt that spans lines is read whole, dropped and refused ([0fc50b9](https://github.com/this-is-tobi/rta/commit/0fc50b9a439b6cab7a564c1dc3351550c53bcd75))
* **kv:** kv set's prompt reads a line of any length, and ^D on an empty one ends it ([fd2c56f](https://github.com/this-is-tobi/rta/commit/fd2c56f104b8a036373bd167747f3430a3df12b9))
* **mcp:** an operator's grant issue or revoke keeps the record it named, exactly, in its row ([f132f47](https://github.com/this-is-tobi/rta/commit/f132f4749b5c0663dd0d9d62bca3f459873b14bd))
* **pkg:** a forced exit during a release's checksums download removes the file it wrote ([723a35e](https://github.com/this-is-tobi/rta/commit/723a35e2abae354477d4ab10de496a640939dbce))
* **pkg:** a forced exit during a tool's download removes the directory it staged ([d5f6cf3](https://github.com/this-is-tobi/rta/commit/d5f6cf30d940b70be1002e5e201b1fbdfa6a0d10))
* **pkg:** a release's checksums file is read up to 1 MiB, the most one holds, and no further ([bff49e8](https://github.com/this-is-tobi/rta/commit/bff49e84227d7963dba02a63d0014b23e968e2a6))
* **plugin:** a remove, and each version a prune takes out, lands whole past a forced exit ([c95c4f0](https://github.com/this-is-tobi/rta/commit/c95c4f0c40ca36df7d61cb9632d0543203a444f2))
* **plugin:** an install fetches a signature into its staging directory, which a forced exit removes ([33c3dd7](https://github.com/this-is-tobi/rta/commit/33c3dd74ead768eed770774370b0a50405d8cfd8))
* **pluginhost:** a forced exit ends the plugins of every host, not only the application's ([2470c0c](https://github.com/this-is-tobi/rta/commit/2470c0cb1cce27d6bdfc50c9d43e759e06b7f19e))
* **pluginhost:** a plugin launch is held off a forced exit, and none starts once one has begun ([44d0c5e](https://github.com/this-is-tobi/rta/commit/44d0c5e549492081c892e44043230766a3b6247b))
* **pluginhost:** the declaration cache's key is read up to 4 KiB, and one larger is no key ([a33abe3](https://github.com/this-is-tobi/rta/commit/a33abe3eaf59897184e8728f5979e291448a2936))
* **plugin:** plugin manifest reads its checksums file no further than one may be ([801aa41](https://github.com/this-is-tobi/rta/commit/801aa41dfb7fb609c1962bbae26c5c4336520a55))
* **plugin:** the TUI's spelling of a call names a character a reader does not see by code point ([c14a619](https://github.com/this-is-tobi/rta/commit/c14a6191979976aee3fef54cb242b4dac3eaa09f))
* **policy:** policy show counts the grants its ceiling suppresses as a sentence counts them ([60e4818](https://github.com/this-is-tobi/rta/commit/60e4818d8628ae2301fcd692985d8c4df59cb4d1))
* **stdio:** a passphrase prompt reads a line of any length, and ^D on an empty one is no answer ([22ae700](https://github.com/this-is-tobi/rta/commit/22ae7006a09a145c2213a364cfa3228216bacecb))
* **tui:** a row action that cannot follow a remote roster to its server is not offered there ([26d4d39](https://github.com/this-is-tobi/rta/commit/26d4d39916fc279327fd09a5c49b168b7ead7ad1))
* **tunnel:** a forward that never came up is reported as the timeout, not as the exit it caused ([be6ea1d](https://github.com/this-is-tobi/rta/commit/be6ea1d7ea319176640977ab0d38f4ac58e6d7e3))

## [0.29.0](https://github.com/this-is-tobi/rta/compare/v0.28.0...v0.29.0) (2026-09-28)


### ⚠ BREAKING CHANGES

* **git:** git.status lists what an ignore file holding a line longer than 64 KiB ignores, with a git.status.ignore warning naming it, and git.diff names rather than shows the untracked files under it.
* **git:** in a working tree whose ignore files hold more than 1 MiB or 10000 patterns, git.status lists what the ones past that ignore, and git.diff names rather than shows the untracked files under them.
* **git:** git.config and git.hooks fail, as git.config.failed and git.hooks.failed, in an environment whose GIT_CONFIG_KEY_n or GIT_CONFIG_PARAMETERS sets a key git refuses to read, or whose GIT_CONFIG_PARAMETERS separates two words by a vertical tab or a form feed.
* **agent:** agent log shows a record column before the arguments, in every output format, once a row it shows holds a record, and a ledger line carries a records field and writes a character that draws as nothing as its JSON escape.
* **audit:** the kube audits refuse a namespace with white space around it, or of white space alone, with audit.kube.namespace.invalid, where they audited the namespace without it or the whole cluster.
* **grant:** grant list --detail rows carry an Artifact column after Capability, so in -o json, csv and yaml every later column moves one place along; the compact roster carries the column too while a grant is marked.
* **grant:** grant allow, grant renew and grant revoke no longer trim the record they are given, so one with white space around it names that record; one that is only white space is refused as grant.scope.blank where it meant every record.
* **git:** git.config and git.hooks fail, as git.config.failed and git.hooks.failed, in an environment whose GIT_CONFIG_COUNT or GIT_CONFIG_PARAMETERS git refuses to run with.
* **git:** a repository whose working tree holds a .gitmodules over 4 MiB is refused as git.repository.toolarge on every git capability.
* **git:** a repository whose index is over 128 MiB, packed-refs over 64 MiB, config over 4 MiB, or HEAD or a loose ref over 1 MiB is refused as git.repository.toolarge on every git capability, and an operator config file over 4 MiB fails git.config and git.hooks.
* **git:** a line git blame has not traced within two seconds carries the commit its walk had reached, with a hash prefixed by ^ and a git.blame.partial warning, where the walk ran for as long as the history took.
* **agent:** agent show, agent pending and agent log show an element of a list argument holding white space, or a character that draws as nothing, quoted with that character named by its code point, where they printed the list with the element as it is.
* **grant:** grant list, grant issue and grant revoke show a record named "any", or "—" in the plan grant issue prints, in quotation marks.
* **grant:** grant list, grant allow, grant issue, grant revoke and the core.grant.required refusal show a record holding white space, or a character that draws as nothing, quoted with that character named by its code point, where they showed it as it is.
* **agent:** agent pending, agent show, agent allow, agent deny and agent log show a record or a string argument holding white space, or a character that draws as nothing, quoted with that character named by its code point, in every output format, where they showed it as it is.
* **agent:** agent show, agent allow and agent deny refuse a request id with white space around it with agent.request.unknown, where they trimmed it and answered the request under the id without it.
* **pkg:** pkg upgrade refuses a target with white space around it with pkg.upgrade.unknown, where it trimmed the white space and upgraded the manager or the tool named without it.
* **net:** net dns refuses a name with white space around it with net.dns.badname, and net hosts toggle refuses a hostname holding white space, a control character or a "#" with net.hosts.badhostname, where both trimmed the white space and acted on the name without it.
* **kv:** kv set and kv rename refuse a key name with white space around it, including a no-break space, with kv.set.padded, where they wrote the name with the white space trimmed. kv rename looks up the key to move as given, so a key given with white space around it is not found.
* **plugin:** a plugin whose input declares Required beside an empty Default, "" or an empty list, fails to load; drop the Default.

### Features

* **doctor:** doctor warns of a grant bound to a plugin build that no longer answers ([4484d10](https://github.com/this-is-tobi/rta/commit/4484d107e2fdd7bae78d0fb37d0a24fc84355830))
* **grant:** grant list names the plugin build each grant is bound to, and marks one replaced ([95e2731](https://github.com/this-is-tobi/rta/commit/95e27314700d77ddf8a1e44a364f00acfb8dba0e))
* **kv:** kv set at a terminal asks for the value, without echoing it, when given none ([13af725](https://github.com/this-is-tobi/rta/commit/13af725182b082ff76e632fad0bb14532002b28c))


### Bug Fixes

* **agent:** a list argument shows each record in it as the gate compares it ([dd29380](https://github.com/this-is-tobi/rta/commit/dd2938022555d86bd426decd00a8f76c73cf8199))
* **agent:** a parked call's record is shown as the gate compares it, quoted when it is padded ([a441c8e](https://github.com/this-is-tobi/rta/commit/a441c8eb0cf5ed975e2927028f7721365a633450))
* **agent:** a role line naming a folder is offered for a parked call on a record under it ([709e6e7](https://github.com/this-is-tobi/rta/commit/709e6e767081004c8efd2a9df34e9472c51c0076))
* **agent:** agent show, allow and deny take a request id exactly as given ([2a02ee7](https://github.com/this-is-tobi/rta/commit/2a02ee78154d63707d84f9983a68a7a58b812486))
* **agentlog:** its errors name the agent log as a thing, never in the agent.log command's words ([50eeb0e](https://github.com/this-is-tobi/rta/commit/50eeb0eed0445f00e1f19e1db8f88a1201f214c7))
* **agent:** the ledger keeps the records a call was judged on, and agent log shows them ([4c745db](https://github.com/this-is-tobi/rta/commit/4c745db054a2ecf9ac0c9fca48d881bdfe700742))
* **atomicfile:** a streamed write holds off an exit for its rename, not while the stream arrives ([b992295](https://github.com/this-is-tobi/rta/commit/b99229542afc8e66f13700d52e825883268f4e26))
* **audit:** a kube audit refuses a namespace with white space around it, and one of white space ([384384d](https://github.com/this-is-tobi/rta/commit/384384d2a21cb1ee3910e07ff47ca4a448379de8))
* **audit:** audit clients --fix names a VS Code input first for a credential in its mcp.json ([f6ef14b](https://github.com/this-is-tobi/rta/commit/f6ef14b229a924795acbe75607db2c04f8c6c991))
* **audit:** audit clients finds a Gemini CLI server declared with httpUrl, and grades it there ([e1b8a59](https://github.com/this-is-tobi/rta/commit/e1b8a59f3161b587f5992fb09c1c80f4f24cf2d3))
* **audit:** audit clients grades a credential named by a reference its client expands as not held ([1661a15](https://github.com/this-is-tobi/rta/commit/1661a151993d5a4420f5b1f0617b57764ee8b733))
* **audit:** audit clients grades a Gemini CLI %VAR% by the system its client runs on ([10d30b1](https://github.com/this-is-tobi/rta/commit/10d30b1ce361b5edffa3ab9c26368abf80b7c962))
* **audit:** audit clients warns when a Claude Code remote server names a variable it reads as empty ([9344940](https://github.com/this-is-tobi/rta/commit/934494094ca94f8ae65ec14361c711861d70a664))
* **cli:** a command that ignores SIGINT or SIGTERM is exited three seconds on, with 130 or 143 ([00f32a1](https://github.com/this-is-tobi/rta/commit/00f32a1f6f3b1be33d4d02ef7326fa1efb107283))
* **cli:** a forced exit inside a prompt starts its error on a line of its own wherever stderr goes ([4c02c5d](https://github.com/this-is-tobi/rta/commit/4c02c5d5cfb2c8773333249db15339f537cf1191))
* **doctor:** doctor names a grant's record as the gate compares it ([d4c6e71](https://github.com/this-is-tobi/rta/commit/d4c6e7176554a595e906f3c49c70eb7c069ee5a1))
* **fs:** fs tree over MCP tells a link's target only when it names places under the roots ([554fad9](https://github.com/this-is-tobi/rta/commit/554fad92872b2409d4fc0d7902ff400c4bed7576))
* **git:** a .gitmodules past 4 MiB is refused before go-git reads it whole ([48acefe](https://github.com/this-is-tobi/rta/commit/48acefe38b4aa589ec4981860f20b2ee0fa7c8dc))
* **git:** a bare repository's commit diff withholds rta's own state where git checks it out ([34853ba](https://github.com/this-is-tobi/rta/commit/34853bac49cd1db52ce75fcb05d522bb48245fc6))
* **git:** a blame stops comparing a commit's tree with its parents' at the walk's deadline ([a6d4c54](https://github.com/this-is-tobi/rta/commit/a6d4c54d149d89d170dc2fcf931efdc0a72dbb17))
* **git:** a checkout whose core.worktree names another directory withholds rta's state there ([1b3006f](https://github.com/this-is-tobi/rta/commit/1b3006fe09803171564708ec2745f0d03fb83e2d))
* **git:** a commit's diff reads at most 64 MiB looking for renames, and pairs the rest by hash ([43ce330](https://github.com/this-is-tobi/rta/commit/43ce330913b7cfc96d0bd0c04358596b628778a0))
* **git:** a diff looks at no more than 10000 files, and counts the ones it did not ([62b0a1d](https://github.com/this-is-tobi/rta/commit/62b0a1d6fbe51508b9af11746ecc09dca1c6f03a))
* **git:** a diff spends at most two seconds matching lines, and names each file it diffed coarsely ([76d527f](https://github.com/this-is-tobi/rta/commit/76d527f6bd6c117ee305559eca296ee832bb3274))
* **git:** a log of no commits is empty, and an empty status, log, branch list or blame says why ([4285716](https://github.com/this-is-tobi/rta/commit/4285716ecf9560acd22184c6c5d3613a04e6bba6))
* **git:** a repository file go-git reads whole is refused past a bound, before it is read ([830e741](https://github.com/this-is-tobi/rta/commit/830e74122bca3424ad49da9bf8ba9c576b221389))
* **git:** a repository in a format go-git cannot read is refused as unsupported, naming why ([9607ddc](https://github.com/this-is-tobi/rta/commit/9607ddc8f94dc24e4ba7f6aa397b90c86afd9220))
* **git:** a sparse checkout opens, and its config.worktree is read as the worktree scope ([b17ebbb](https://github.com/this-is-tobi/rta/commit/b17ebbbd4c89c5b975cae777e4eb67d6dd98eafa))
* **git:** a status applies at most 1 MiB and 10000 patterns of ignore files, and names the rest ([c1e66da](https://github.com/this-is-tobi/rta/commit/c1e66da1050b2e900dc21966eacb99ed33107060))
* **git:** a status ignores what core.excludesFile and info/exclude ignore, as git does ([8c3e46c](https://github.com/this-is-tobi/rta/commit/8c3e46c82598df5e188b5dcb78084efdaaecb3ea))
* **git:** an ignore file is read as git reads it, and one with a line go-git stops at is named ([8e1b8de](https://github.com/this-is-tobi/rta/commit/8e1b8de9f7e02136eff0ebb7524b03fd4ae3b3de))
* **git:** git blame in a bare repository puts its file to the gate where git checks it out ([285cea0](https://github.com/this-is-tobi/rta/commit/285cea0cce2477ae00571cb8b3a8f4fc317cf219))
* **git:** git blame spends at most two seconds on a history, and marks the lines it did not trace ([d0f9451](https://github.com/this-is-tobi/rta/commit/d0f9451eed8e91b7de15635933c39d0a36cdbe19))
* **git:** git.config and git.hooks read every system file git's builds read, as its environment says ([2e5189e](https://github.com/this-is-tobi/rta/commit/2e5189e84bfaa622f506c3fb07ec9b407069543d))
* **git:** git.config and git.hooks read the config git's environment sets for one command ([bce00bd](https://github.com/this-is-tobi/rta/commit/bce00bd5503b62a353839c34bbf4bb99449f9e0d))
* **git:** git.status marks a path whose kind changed T, as git status does ([65ad35a](https://github.com/this-is-tobi/rta/commit/65ad35a77954a4e03676eddcf6707dc4add23f1f))
* **git:** rename detection stops at git's limit of files and at its share of the call's time ([905fd9e](https://github.com/this-is-tobi/rta/commit/905fd9eeace7f63c22eef4542c892cad5d3812bf))
* **git:** the command scope is read as git reads it, its count, its white space and its keys ([3dca901](https://github.com/this-is-tobi/rta/commit/3dca901f5d914c9e83716381f908c70a425a13c6))
* **git:** with core.ignorecase set, a status matches ignore patterns in either case, as git does ([aa2a690](https://github.com/this-is-tobi/rta/commit/aa2a69085f83f1970800c57dd2d07a1519ea3315))
* **grant:** a held record holding a tab is not offered to revoke or renew as another record ([6a19790](https://github.com/this-is-tobi/rta/commit/6a1979052a7282441586941b7d7a8a09af2e0986))
* **grant:** a held record offered to revoke or renew is described as the gate compares it ([62eddea](https://github.com/this-is-tobi/rta/commit/62eddea2f6d8db0215bc5d103754cfe7756d8926))
* **grant:** a record spelled like the roster's word for none is shown quoted ([ffc8492](https://github.com/this-is-tobi/rta/commit/ffc8492c94e8cd0ca68c67a14f646b0d24b1ec60))
* **grant:** grant allow, renew and revoke take a record as given, and refuse white space alone ([3d692c5](https://github.com/this-is-tobi/rta/commit/3d692c53ed03fc492885feefd6ef4438e9716a08))
* **grant:** grant list and a grant refusal show a record as the gate compares it ([b20deed](https://github.com/this-is-tobi/rta/commit/b20deed7d468ae3f4c0fc9ef882511673a6d3ee6))
* **grant:** one grant, and one operator key, is counted in the singular ([76a7651](https://github.com/this-is-tobi/rta/commit/76a7651efcd4e783fd65dc8239755fafd9888ec0))
* **keys:** a key pair keys add or keys restore writes lands whole past a forced exit ([8cec1ae](https://github.com/this-is-tobi/rta/commit/8cec1aed63849b80856d2434eb5d66d6f3e6628b))
* **kv:** a value piped through --file /dev/stdin is labelled by what it holds, as piped ([1fa8f89](https://github.com/this-is-tobi/rta/commit/1fa8f89648c941f2523d5a8bbf43ed2e6e2b0ef0))
* **kv:** kv set and kv rename refuse a key name with white space around it ([f766f5b](https://github.com/this-is-tobi/rta/commit/f766f5b3b68cd0b3edc0d9959ac084c016cfa5e9))
* **mcp:** a link the caller named is described only by names under the server's roots ([0c0a1dd](https://github.com/this-is-tobi/rta/commit/0c0a1dded521346eb5ded1e7aa87e01414a17042))
* **mcp:** a tool's schema publishes no empty default ([65aff09](https://github.com/this-is-tobi/rta/commit/65aff09c161608f0ead8810c25add0a068ac9431))
* **mcp:** a value of the wrong shape is refused naming the "x" argument, as the tool's schema has it ([3f389fd](https://github.com/this-is-tobi/rta/commit/3f389fd5545ae3aa2116fc2376a6180da9927421))
* **mcp:** an option miss is hinted naming the "x" argument, as its refusal names it ([e310c19](https://github.com/this-is-tobi/rta/commit/e310c192bfc4a98d3f2e6fb627f290775bdd2e2d))
* **mcp:** serve --help names what --http hides from the list the locality gate reads ([bfe73e4](https://github.com/this-is-tobi/rta/commit/bfe73e4046109bc32ce47d3ed3206e15baf0a219))
* **net:** a hosts or resolver backup is held to the cap the read before it was ([7d5b01f](https://github.com/this-is-tobi/rta/commit/7d5b01f46cc71e226c315afd8ee8e753561e1e3b))
* **net:** a proxy value is masked up to its last @, past a password's raw /, ? or # too ([00b74c9](https://github.com/this-is-tobi/rta/commit/00b74c9ac1f697e50d2c022f9cc6fdda9c069027))
* **net:** net dns and net hosts toggle refuse a name with white space around it ([888dab3](https://github.com/this-is-tobi/rta/commit/888dab34c3ba4cc54fb2d358ec9d3765ebc799bf))
* **net:** the overview reads resolv.conf as a file, to net.resolver.list's cap ([3d73289](https://github.com/this-is-tobi/rta/commit/3d732890c3f3e01355b6f577cde3ff0eb5f7eab8))
* **pathguard:** a path the handler reached is refused without asking the caller for another ([c6c8fa5](https://github.com/this-is-tobi/rta/commit/c6c8fa5c71d9863d86cc7bc5e2c4c5515e4b8b92))
* **pkg:** pkg upgrade takes its target as given, and one with white space around it is unknown ([87dc4c9](https://github.com/this-is-tobi/rta/commit/87dc4c9ca8b3d9f676d118565fefcb4b44d2f725))
* **plugin:** a call spelled for the CLI joins a switch turned off to its flag, --tls=false ([10e161d](https://github.com/this-is-tobi/rta/commit/10e161dfee18373ee88819eb643ebb5d31914af6))
* **plugin:** a forced exit during an install's fetch removes the download it staged ([ed345d6](https://github.com/this-is-tobi/rta/commit/ed345d6b2cbb83f1a021ed451d7e2c5f3ff85447))
* **plugin:** a missing input names the call as the caller's surface spells it ([9ebe99e](https://github.com/this-is-tobi/rta/commit/9ebe99ea600260ed4925c85763e3b676c82be209))
* **plugin:** a required input declares no default at all, an empty one included ([42e758d](https://github.com/this-is-tobi/rta/commit/42e758d1e85619444d3cf05d01eb9a8cffa9b6a6))
* **plugin:** a shape, option or range refusal names the call as the caller's surface spells it ([d9c8f4c](https://github.com/this-is-tobi/rta/commit/d9c8f4c9b4d8d38883c3fa931eeb59c8858c3aa0))
* **plugin:** an install's placement, trust and lock entry land together past a forced exit ([438b4b9](https://github.com/this-is-tobi/rta/commit/438b4b9676683d26a9fa230481162b6734958dd1))
* **pluginhost:** a declaration cache entry is read up to 16 MiB, and one larger is a miss ([a64e36e](https://github.com/this-is-tobi/rta/commit/a64e36ec74af0f7a790baa538c768a9ba81e439c))
* **pluginhost:** a declaration cache entry is written through atomicfile, held off a forced exit ([076612a](https://github.com/this-is-tobi/rta/commit/076612a0c3750d3b7ceec19c11c1b9c17c10a382))
* **shellquote:** a character that draws as nothing is spelled by its bytes in a command shown ([2ad742e](https://github.com/this-is-tobi/rta/commit/2ad742e59ca703d183ab25685b67e06ffbc22182))
* **textclean:** a record ending in a Braille blank or a null notehead is shown quoted ([838e7ee](https://github.com/this-is-tobi/rta/commit/838e7eecbb4cce7cc1fb4f7133676aa742a3f877))
* **tui:** x and n on a grant row seed the record and connection the grant holds ([764d86a](https://github.com/this-is-tobi/rta/commit/764d86aadac83e0979bd59fd7448f4450f71309b))


### Performance Improvements

* **atomicfile:** a capped read takes the memory the file holds, not the memory its cap allows ([a963560](https://github.com/this-is-tobi/rta/commit/a9635607201bcd70cdb1b842192b6a537b2374cb))
* **git:** a call keeps up to 50 packfiles open while it reads, and closes them when it returns ([4d5bf7c](https://github.com/this-is-tobi/rta/commit/4d5bf7c49131ddb90498085878290402431caf33))
* **git:** a working tree's diff and status read each directory once, and the index by halves ([d5e471e](https://github.com/this-is-tobi/rta/commit/d5e471eb5d6079eab53e075a58f250fb2c2e53a7))


### Code Refactoring

* **shutdown:** store writes and an edit's plaintext hold off an exit, and an editor has the tty ([31cc758](https://github.com/this-is-tobi/rta/commit/31cc758f4988971415be72e08509300383e14f06))


### Dependencies

* the binary size ceiling is 50 MB, and AGENTS.md states it ([a38e708](https://github.com/this-is-tobi/rta/commit/a38e708c1e1c6a1619a50ab4e9567bc63ec412ef))

## [0.28.0](https://github.com/this-is-tobi/rta/compare/v0.27.0...v0.28.0) (2026-09-27)


### ⚠ BREAKING CHANGES

* **plugin:** plugin index update exits non-zero when an index it pulled holds no manifest rta can read, with plugin.index.empty, or with the code of the first manifest it could not parse when every one it holds is malformed.
* **grant:** a call naming a record with white space around it is no longer covered by an exact grant on the trimmed name, and asks for its own.
* **git:** git blame refuses a history it would read more than 64 MiB of in all with git.blame.toolarge, where it blamed any history whose every version and every step stayed within bounds.
* **audit:** audit deps and audit why refuse a manifest named on its own that is over 64 MiB with audit.deps.toolarge, and one that is a named pipe, a socket or a device off the CLI with audit.deps.notafile. audit clients grades no agent config over 64 MiB, and names it as one it could not read.
* **plugin:** a plugin declaring a list argument that is not the last the command line takes fails to load. Make the argument after it a flag, or the list the last argument.
* **cli:** a capability declaring an optional argument before a required one takes the required one first. `rta git blame <repo> <file>` is now `rta git blame <file> <repo>`, and a plain `rta git blame <file>` blames the file in the current directory's repository.
* **plugin:** a plugin declaring an input both Required and with a non-empty Default fails to load. Drop Required to keep the default, or drop the Default to keep it required.
* **fs:** fs hash with an expect holding no checksum, such as the prefix sha256 and its colon alone, is refused with fs.hash.expect instead of hashing the file without comparing it.
* **net:** net hosts toggle on a name parked at more than one IPv4 address, or at more than one IPv6 address, is refused with net.hosts.ambiguous instead of enabling every entry.
* **net:** net hosts add, rm and toggle on a hosts file that is a symbolic link are refused with net.sysfile.managed instead of replacing the link with a regular file.
* **builtin:** cert, fs hash and the net hosts and resolver capabilities refuse a named pipe, a device or a directory everywhere but the CLI, with cert.file.notafile, fs.hash.notafile or net.sysfile.notafile. A certificate file over 16 MiB, a hosts file over 32 MiB and a resolv.conf over 1 MiB are refused on every surface, with cert.file.toolarge or net.sysfile.toolarge.
* **git:** run from inside a checkout's .git directory, the git capabilities open that directory as the repository, with no working tree, as git does, rather than the checkout around it.
* **git:** git.blame is refused as git.blame.toolarge for a file larger than 16 MiB at HEAD or in its history, or one added or renamed in a commit that changed more than 64 MiB beside it, rather than answered.
* **git:** git.hooks rows carry a third column, Path. Over MCP, a hooks directory outside the server's roots, as a core.hooksPath in the operator's own config usually names, is refused as core.mcp.path.outside instead of the repository's unused hooks being listed.
* **git:** from a terminal outside the checkout, rta git blame and rta git log --file take a relative file from the current directory rather than the repository root, so `rta git blame repo README` is now `rta git blame repo repo/README`.
* **git:** over MCP, a linked worktree or a submodule checkout whose git directory is outside the server's roots is refused as core.mcp.path.outside. Serving a root that also holds the main checkout opens it as before.
* **audit:** audit web refuses a host argument with no host name in it, such as a bare `:8443` that used to audit this machine, as audit.web.badhost; name the host, localhost:8443.
* **audit:** the kube audits refuse a namespace the cluster does not have with audit.kube.namespace.notfound, where they answered a report about it, and each narrowed run makes one namespace lookup more.
* **audit:** audit deps and audit why refuse a file named on its own that is no manifest they read, as audit.deps.format, where they answered a report with no dependencies in it.
* **audit:** audit mail refuses with audit.mail.resolver when every lookup it made failed, where it answered a report of failed rows graded ok.
* **audit:** audit web refuses a host argument that carries userinfo, with or without a scheme, as audit.web.badhost; pass the host after the @.
* **agent:** agent allow with both --role and --server is refused and answers nothing; answer the call, then issue each of the role's lines with grant allow --server.
* **agent:** agent allow --ttl on a record ending in a slash releases the call and issues no standing grant; grant allow issues the folder deliberately.
* **http:** http.* refuses, on every surface, a destination in shared address space, a Tailscale peer's included, or in 0.0.0.0/8, 192.0.0.0/24, 198.18.0.0/15 or 240.0.0.0/4, a multicast or site-local one, one in the local-use NAT64 prefix, and an IPv6 address carrying an IPv4 one it refuses.
* **grant:** a folder grant no longer covers a call whose record holds an escaped, doubled, backslashed, overlong, lookalike or padded dot segment, and grant allow refuses a folder scope holding one; such a record is reachable through an exact grant.
* **kv:** kv env with two keys whose variable names coincide exits with kv.env.collision instead of printing both lines. Rename one of the keys, or export them in separate calls with different prefixes.
* **plugin:** an allow list in the system root's trusted.json is ignored, and a stored grant naming a location the plugin does not declare opens nothing. Run rta plugin allow for each plugin that should read a credential location, or set RTA_ALLOW_PLUGINS on the image.
* **kv:** a kv.rename grant naming a single key no longer authorizes moving it to a name the grant does not cover. A folder grant covers moves inside the folder, and a grant for one key needs a second one naming the new name.
* **kv:** kv_show over MCP no longer carries a copy row, and its reveal and history rows hold the kv_get and kv_history calls an agent makes instead of `rta` command lines. The CLI's kv show keeps every row as it was.
* **fs:** fs tree with detail keys its not-shown rows "below depth" and "past limit" instead of "below --depth" and "past --limit". A script reading them from -o json or from the fs_tree tool reads the new keys.
* **init:** rta init writes a key/value view to stdout in the format -o asks for once the form is closed, where it wrote "✓ wrote <file> — run `rta` to see your dashboard" or "nothing written". A script that read that line should read the "wrote" or "unchanged" pair of -o json.
* **mcp:** rta mcp install writes a key/value view to stdout in the format -o asks for, where it wrote "✓ registered with <client>", "would run <command>" or "Add this to <file>" and the block, and the client's own command now writes to stderr rather than stdout. A script that read the block should read the "block" pair of -o json. A default output format that names none refuses it, exit 2, before the client's command runs.
* **plugin:** rta plugin new writes a key/value view to stdout in the format -o asks for, where it wrote "Created <dir>" and a page of steps, or "would write N files in <dir>" and a list under --dry-run. A script that read that text should read the "created" pair of -o json, which names the directory by its full path, and the "files" pair. A default output format that names none refuses it, exit 2, before it writes anything.
* **plugin:** rta plugin untrust writes a key/value view to stdout in the format -o asks for, where it wrote "withdrew N approvals — ..." or, for --all with nothing to withdraw, "no plugin artifact is trusted". A script that read that text should read the "untrusted" and "approvals" pairs of -o json. A default output format that names none refuses it, exit 2, before it withdraws anything.
* **policy:** rta policy require writes a key/value view to stdout in the format -o asks for, where it wrote "✓ <file> now requires a .rta-policy.yaml" and a line about this directory, on stderr when the directory had none. A script that read that text should read the "wrote" and "this directory" pairs of -o json. A default output format that names none refuses it, exit 2, before it writes anything.
* **policy:** rta policy init writes a key/value view to stdout in the format -o asks for, where it wrote "✓ wrote .rta-policy.yaml" and two lines of prose. A script that read that text should read the "wrote" pair of -o json, which names the file by its full path. A default output format that names none refuses it, exit 2, before it writes anything.
* **grant:** with the guard orphaned, `rta grant list` without --detail answers -o json and -o yaml with {"type": "table", "rows": []} and a warning coded core.grant.guard.orphaned, where it answered {"type": "text", "body": "guard  ORPHANED — ..."}, and -o csv writes the header row with the warning as a "#" note. A script that read `.body` should test for that code in `.warnings` instead.

### Features

* **plugin:** a hint names a positional input by its slot, and a call with its inputs, per surface ([183083e](https://github.com/this-is-tobi/rta/commit/183083e27ce2330c38e5315fdf48947aa7c209c0))
* **plugin:** a message names a capability and an input as its caller's surface spells them ([3954a0e](https://github.com/this-is-tobi/rta/commit/3954a0e77e8257f8432e1feff9951af8d16ae1bf))
* **plugin:** a page hands over a whole call, values and all, spelled for the surface asking ([023c4cf](https://github.com/this-is-tobi/rta/commit/023c4cf7c23ca1ea046c2b96c37c497305867c4d))
* **plugin:** a placeholder in a call the SDK spells stays bare, as a usage line writes it ([e71a56c](https://github.com/this-is-tobi/rta/commit/e71a56cd1ff0272cb1eaeb29e27cbced4a915b1a))


### Bug Fixes

* **agent:** a parked call naming several records is offered a role with a line for each ([96409b7](https://github.com/this-is-tobi/rta/commit/96409b74e9c82eef28398c0c2d3efba48f35d52c))
* **agent:** agent allow --ttl issues no grant on a record that is a folder, and says how to ([4f5f12a](https://github.com/this-is-tobi/rta/commit/4f5f12a63156de9f14b799ea6eeaf43e5d0b39e9))
* **agent:** agent allow given a server refuses --role as it refuses --ttl, rather than dropping it ([cfd1782](https://github.com/this-is-tobi/rta/commit/cfd17824d00ebf37eb51a74222826d243731356b))
* **agent:** agent allow holds each record a call names to the ceiling, and --ttl grants each ([8316101](https://github.com/this-is-tobi/rta/commit/8316101402b5bee52f79f69dd1836bfb07d54ade))
* **agent:** the consent pages name the calls that answer them as the surface showing them ([e427f38](https://github.com/this-is-tobi/rta/commit/e427f380d0515b81d8ba1d82eb345caf01b6db91))
* **audit:** a dependency walk bounds the chains it queues, not only the ones it takes ([c2920d6](https://github.com/this-is-tobi/rta/commit/c2920d63183dd39d35410329f776fd9aab97e865))
* **audit:** a kube audit narrowed to a namespace that does not exist refuses, not reports ([5c0b960](https://github.com/this-is-tobi/rta/commit/5c0b960b3f0f3a880925cd713ea8afddf1a915dc))
* **audit:** a package with a long dependency list is read in time linear in its length ([78d2514](https://github.com/this-is-tobi/rta/commit/78d2514bd5f53c7f08c6d4db1f2109d526d55b2e))
* **audit:** a pnpm v5 package with a peer suffix is read as the package and version it is ([c0d9296](https://github.com/this-is-tobi/rta/commit/c0d929688925741263bf7f8e129de1b73ae9b297))
* **audit:** a TOML lockfile's subtables no longer mark the package they belong to as local ([212ea25](https://github.com/this-is-tobi/rta/commit/212ea2590ef62dd494ef18a12f66a50d1dc0a45c))
* **audit:** an advisory GitHub grades MODERATE is graded medium ([c484183](https://github.com/this-is-tobi/rta/commit/c4841835f9c9939913cff849f9896e32051b66b1))
* **audit:** an audit finding or hint names its inputs and capabilities as the caller has them ([b15ffb6](https://github.com/this-is-tobi/rta/commit/b15ffb60fcd0327b26c17c56d54480c3e573596f))
* **audit:** an audit names the checks that could not run in its overall, never "no issues found" ([5b0a278](https://github.com/this-is-tobi/rta/commit/5b0a278b381f751178db392a4cde727fd597169c))
* **audit:** an offline, narrowed or selector-less audit counts what it skipped in its overall ([6168d56](https://github.com/this-is-tobi/rta/commit/6168d56808422a939834edc84ed5d60718097809))
* **audit:** audit clients grades every server a file declares, two sharing a name included ([462c1bd](https://github.com/this-is-tobi/rta/commit/462c1bd19d0be53fd6b9033f65b43d955e3e436b))
* **audit:** audit clients grades the servers in Codex's config.toml as it grades JSON ones ([ba2b6d4](https://github.com/this-is-tobi/rta/commit/ba2b6d44a45f051f69403de3d512943e6950b80d))
* **audit:** audit clients reads npm exec, uv tool run and yarn dlx as the runners they are ([4c89fc5](https://github.com/this-is-tobi/rta/commit/4c89fc526feed0448080cf449d8966ecfc86194f))
* **audit:** audit clients reads the package each runner launches, and pins it in its own syntax ([a9c8103](https://github.com/this-is-tobi/rta/commit/a9c81039f3bf2b72b90b59014cda208c4dd075c8))
* **audit:** audit deps asks OSV about the module a go.mod replace builds, not the one it requires ([41dbba3](https://github.com/this-is-tobi/rta/commit/41dbba39e1028cdcd634384029153afa085a708c))
* **audit:** audit deps reads a named requirements file by any name, and refuses one it cannot read ([a5d9260](https://github.com/this-is-tobi/rta/commit/a5d9260e43209a7f5df80930ce1f771eb984df90))
* **audit:** audit deps reads an aliased npm dependency as the package it installs ([ab33e7b](https://github.com/this-is-tobi/rta/commit/ab33e7b1e2f8304ab04d707e572ae50f7f902875))
* **audit:** audit deps reads every level of a v1 package-lock, nested copies included ([795b70f](https://github.com/this-is-tobi/rta/commit/795b70f4f1b94e8a1ee82d1329aff8a592f78ced))
* **audit:** audit deps, why and clients read a manifest or an agent config only as a regular file ([8fa9605](https://github.com/this-is-tobi/rta/commit/8fa9605fccb570af32f3b43ed5ba1f5379d2b783))
* **audit:** audit deps' next step says what a full scan adds, not that the rows lack a severity ([e3ac0bb](https://github.com/this-is-tobi/rta/commit/e3ac0bb346e635dd637fdd5c6feefa38a4652f79))
* **audit:** audit web grades a host that speaks only TLS 1.0, 1.1 or a broken cipher ([2d1cad8](https://github.com/this-is-tobi/rta/commit/2d1cad8a51903775ad857112a92e243b647014ae))
* **audit:** audit web reads an HSTS max-age quoted or spaced as RFC 6797 allows ([e3daf8b](https://github.com/this-is-tobi/rta/commit/e3daf8b5b309558918d90f562275e3172d06663e))
* **audit:** audit web refuses a host with credentials before it, as audit mail does ([6ebc021](https://github.com/this-is-tobi/rta/commit/6ebc02137aafe86a730490c6ce6cd75624f166aa))
* **audit:** audit web refuses a value that names no host, rather than requesting it as it stood ([930a330](https://github.com/this-is-tobi/rta/commit/930a3308e2c5d9cb79ff73818840fb8839f53658))
* **audit:** audit web warns on a Via header only when it names a product's version ([ce62ee9](https://github.com/this-is-tobi/rta/commit/ce62ee9b6708d577229a9c2d29980518d94ca408))
* **audit:** audit web's csp and exposure rows read every line of a header sent twice ([24abfc4](https://github.com/this-is-tobi/rta/commit/24abfc47d83de82ed076932f507e1beebe5ef684))
* **audit:** audit web's framing row counts a header only when it keeps some site out ([ca505ac](https://github.com/this-is-tobi/rta/commit/ca505acd1e65b8f87ebd76b9f8ae5a8a0f7b8e34))
* **audit:** resolving a package-lock's declarations spends a budget, not the file's depth ([c2f41ce](https://github.com/this-is-tobi/rta/commit/c2f41ce398c112280864f0bc8bbfd3d91ceec447))
* **audit:** the copies of a package are counted once per inventory, not once per affected package ([c278117](https://github.com/this-is-tobi/rta/commit/c278117ae34e39a1b193fef52865faf9620a681b))
* **builtin:** a named file is read only up to its format's cap, and off the CLI only if regular ([3a110f1](https://github.com/this-is-tobi/rta/commit/3a110f1a0955fb05f739a278e64d01b06b50f99e))
* **cert:** cert and net probe inspect a host that speaks only TLS 1.0 or 1.1, and name its protocol ([b06833c](https://github.com/this-is-tobi/rta/commit/b06833ce74ded3744e4f3d8288f138d03c7a044f))
* **cert:** cert pem's refusals name include as an input, not as a flag ([ce58971](https://github.com/this-is-tobi/rta/commit/ce589713c5e5473b3cbd52563e80de106c806e80))
* **cli:** -o md draws an error or warning code as it is, in a span nothing in it can close ([593ca05](https://github.com/this-is-tobi/rta/commit/593ca0546bf84c7dea27386b801a932e5805ef76))
* **cli:** arguments bind in the order the usage line shows, required ones first ([445fc54](https://github.com/this-is-tobi/rta/commit/445fc54b77a6cc289b6b61a549c37f75aec8210d))
* **codec:** a hint sends an agent to the codec_jwk tool, not to `rta codec jwk` ([3aca2d0](https://github.com/this-is-tobi/rta/commit/3aca2d09f3f49a921a0c0528d505964f39fc9616))
* **eol:** a range's upper bound takes every cycle under it, so python ..3 includes 3.13 and 3.8 ([77119d7](https://github.com/this-is-tobi/rta/commit/77119d7eedb247891d3978b824218831d79836c9))
* **eol:** an eol hint names eol.products and its inputs as the surface asking calls them ([56a8f69](https://github.com/this-is-tobi/rta/commit/56a8f697c1f8f4cadb67c2ea328763a00ba514cf))
* **fs:** fs hash refuses an expect that holds no checksum rather than skipping the comparison ([45fa100](https://github.com/this-is-tobi/rta/commit/45fa100a28300c6603438263538bd42a5c5a2067))
* **fs:** fs hash takes a pasted checksum's first word, so a colon in the filename is not a prefix ([5200e58](https://github.com/this-is-tobi/rta/commit/5200e584291df5a2de3ed777500fe02d867f5135))
* **fs:** fs tree's detail names the walk's bounds by their inputs, never as flags ([b65175f](https://github.com/this-is-tobi/rta/commit/b65175f4e7b9243d17bc27dc7a1f246bc0b08581))
* **gen:** gen overview's Command column is the call an agent makes, not a command line ([8289c09](https://github.com/this-is-tobi/rta/commit/8289c09424ecf295262cd3b23606978a4679eea0))
* **git:** a .git file, commondir or alternates entry leading out of the roots is refused ([5a56e6a](https://github.com/this-is-tobi/rta/commit/5a56e6aba8a0ce84a3402830f3e9265f7f1dd32d))
* **git:** a bare repository under the roots opens over MCP, and its file is named from its root ([9ede3d2](https://github.com/this-is-tobi/rta/commit/9ede3d2cd68dc50359be1319934f484b12f125a1))
* **git:** a diff names a file the path gate refuses instead of showing it, rta's own state first ([b553ce9](https://github.com/this-is-tobi/rta/commit/b553ce988cc818c1e4aff422a17cba4a21e7a26b))
* **git:** a diff names a pipe, socket or device in the working tree instead of waiting on it ([672b764](https://github.com/this-is-tobi/rta/commit/672b76406ab1f8b35292d675b3c458a4e1fe4aac))
* **git:** a diff shows a symlink by its text, and names a file it cannot read beside the rest ([912a800](https://github.com/this-is-tobi/rta/commit/912a800c96280837b9331c46052ee0cc3286d7c3))
* **git:** a pipe where a repository keeps a file is refused, not waited on ([672edb0](https://github.com/this-is-tobi/rta/commit/672edb01df1c98a8a36f8f7c6339b18fc624ad01))
* **git:** a worktree diff lists its files in path order, as git does, the same on every call ([4078e42](https://github.com/this-is-tobi/rta/commit/4078e42bc3f22c13b8eb73753255299cb97ded52))
* **git:** a worktree diff names a moved submodule by its commits, as a commit's diff does ([3746b19](https://github.com/this-is-tobi/rta/commit/3746b195b45b8fd58c686d17ecc09667c3a8936e))
* **git:** a worktree diff reads a bounded amount in all, as a commit's does ([717fdba](https://github.com/this-is-tobi/rta/commit/717fdbadeb5ea95535d28086a532931e7d412736))
* **git:** blame's and log's file is taken from the current directory on every surface, as git does ([237efed](https://github.com/this-is-tobi/rta/commit/237efed418c332bfbf841101165f1c68a8da607e))
* **git:** git blame reads at most 64 MiB of a file's history in all, and refuses one past it ([c1ac417](https://github.com/this-is-tobi/rta/commit/c1ac4172f3ae1acb81551083b25a1fe108fe901c))
* **git:** git blame refuses a file over 16 MiB at HEAD or in its history instead of reading it ([e1605e8](https://github.com/this-is-tobi/rta/commit/e1605e83e0eec7e2fcca2cb06f7452062bc62a2e))
* **git:** git config shows both global files git reads, not the first of them that exists ([85e6e6e](https://github.com/this-is-tobi/rta/commit/85e6e6ec105d522296f2baabcfa3db1c0d8f141b))
* **git:** git hooks lists the directory core.hooksPath names, and where each hook is ([15bcd02](https://github.com/this-is-tobi/rta/commit/15bcd02af1d06444932b924ccea27001cac620fd))
* **git:** git status, diff and overview write nothing for a submodule initialised and never cloned ([7eab404](https://github.com/this-is-tobi/rta/commit/7eab404e4878fdd4722019b7821dce2d6e5aae49))
* **grant:** a call's record is judged as the handler receives it, padding and all ([1940b7f](https://github.com/this-is-tobi/rta/commit/1940b7f9afb841c6ad6eab7d30a6aa21e42866ca))
* **grant:** a folder grant covers no record a target would decode into a climb out of it ([06722cf](https://github.com/this-is-tobi/rta/commit/06722cfaa050b6f4ff55c37e2237a781ff7fd34d))
* **grant:** grant list with the guard orphaned answers its table, the tamper sign as a warning ([c2993fc](https://github.com/this-is-tobi/rta/commit/c2993fcbde9abb8a20245f0499ddda4f33e56b83))
* **grant:** grant names its inputs and next calls as the TUI and the CLI each spell them ([e9c5521](https://github.com/this-is-tobi/rta/commit/e9c5521fb3d401d9866459425f01f671cba81558))
* **grant:** grant revoke and list given a server narrow to --role, as they do locally ([e26e821](https://github.com/this-is-tobi/rta/commit/e26e82118fa7bb0b9bb5f4554484dab51f24b6db))
* **http:** a blocked destination's hint tells a person the guard holds at the terminal too ([0c72fad](https://github.com/this-is-tobi/rta/commit/0c72fadd3d74aec2dfaec00ee67d52eb21d4c2f3))
* **http:** a proxy named without a port is trusted at the port the transport dials it on ([d83c70f](https://github.com/this-is-tobi/rta/commit/d83c70f103c74c444fada4614c18b5e2218ef574))
* **http:** an http refusal names the timeout argument and http.status as the caller has them ([a3cd84f](https://github.com/this-is-tobi/rta/commit/a3cd84f84caf9b422865832fa12307ad8bc19746))
* **http:** http refuses an IPv4-translated or a Teredo address that carries a blocked IPv4 one ([9a875ef](https://github.com/this-is-tobi/rta/commit/9a875ef91b7da7b1bff074db4b5ffc3c2484542c))
* **http:** http refuses shared, reserved and translated addresses, cloud metadata's among them ([70f8afd](https://github.com/this-is-tobi/rta/commit/70f8afdd1ec87c944a3f5b811b2030d741aef7fc))
* **init:** init --dry-run asks its questions and writes nothing, and says what it would write ([5ccb5bd](https://github.com/this-is-tobi/rta/commit/5ccb5bd39f9f179920564ae490d15d4cff86eb79))
* **init:** init answers with the file it wrote and the answers it holds, as -o asks ([a253377](https://github.com/this-is-tobi/rta/commit/a253377c9044e5478a9ca8762e84783dfc04cfb6))
* **init:** init asks its questions on the terminal whatever stdout is, and answers on stdout alone ([502a02b](https://github.com/this-is-tobi/rta/commit/502a02bdfd19fe3ba63ba5216659554f4853d349))
* **keys:** keys names its inputs and next calls as the TUI and the CLI each spell them ([4d5fd8e](https://github.com/this-is-tobi/rta/commit/4d5fd8ee12810ba86b2cce159f7c3827c57c0520))
* **kv:** a locked key on a store that exists points at kv.rekey for one that needs no passphrase ([cfb584d](https://github.com/this-is-tobi/rta/commit/cfb584df66ad6e45ec1f0144ad05f0ba66faf8bb))
* **kv:** a recipient that spells a key is that key, never a file named after it ([99b25bc](https://github.com/this-is-tobi/rta/commit/99b25bc1f17a3a67a10b2bc2a450fa775bdf7872))
* **kv:** a rename grant has to cover the name a key moves to as well as the key ([3f26f4b](https://github.com/this-is-tobi/rta/commit/3f26f4b8b4cfec57614a08004ab5053cc1babae5))
* **kv:** kv env refuses two keys that become one variable rather than printing both ([610bd7e](https://github.com/this-is-tobi/rta/commit/610bd7ea9d042b09f8b409021ac9a2d52aef68e6))
* **kv:** kv names its tools, inputs and calls as the surface asking has them ([c46bd90](https://github.com/this-is-tobi/rta/commit/c46bd90b79fc9dd85d3e469b6b0bc1bb3bfe3f66))
* **lock:** a lock's page names the call that lifts it as the surface showing it ([1a37f9d](https://github.com/this-is-tobi/rta/commit/1a37f9d044c5618341049cfb88400c480671cdbd))
* **mcp:** a handler is told a path it was given was a link, so net resolver list says who owns it ([2ee0d7d](https://github.com/this-is-tobi/rta/commit/2ee0d7d9657a4efc610ca36fe0325ee59eff4b15))
* **mcp:** a required input the operator's config gives is not required in the tool's schema ([c06776a](https://github.com/this-is-tobi/rta/commit/c06776a3cd85b64580751f8a7670e4e3b12ae6d6))
* **mcp:** a tool description names an input as `key` and a capability by its ID, not a flag ([3d1f399](https://github.com/this-is-tobi/rta/commit/3d1f3997fee022eaa2e819e14a66d819bb4d4019))
* **mcp:** an agent reads a command line only as one to ask the operator to run ([58d0a93](https://github.com/this-is-tobi/rta/commit/58d0a9307e9632bda5a57502b40bbd5e15a6572c))
* **mcp:** mcp install answers with what it registered or the block to add, as -o asks ([c9336c3](https://github.com/this-is-tobi/rta/commit/c9336c3267b36311f03789bcd78d05e9017e98d1))
* **mcp:** mcp install prints the block to paste as it is, after its pairs, on any terminal ([b98d224](https://github.com/this-is-tobi/rta/commit/b98d224bfe1023062ad2ac9ae5ab8461650b1afe))
* **net:** a hosts or resolver backup creates rta's data directory owner-only, and is 0600 ([d7fba2f](https://github.com/this-is-tobi/rta/commit/d7fba2fc747e42d429d641b8bf6905f89ab0a36f))
* **net:** a hosts or resolver write refused for want of root names the command for whoever runs it ([7741fdc](https://github.com/this-is-tobi/rta/commit/7741fdce66b684c4c2bfc486d6054e8b1a0721a9))
* **net:** a net refusal names its arguments and tools as the surface asking gives them ([041a201](https://github.com/this-is-tobi/rta/commit/041a2013389bd59fa72ccd72aef97506abca95d8))
* **net:** net hosts add, rm and toggle refuse a hosts file that is a symlink, naming its target ([bf0f6b6](https://github.com/this-is-tobi/rta/commit/bf0f6b6c94664627636a5a0cd40f844dea2e01fd))
* **net:** net hosts toggle parks a name live on any line, and will not guess between parked ones ([066fc67](https://github.com/this-is-tobi/rta/commit/066fc67f734e39134e692b3f1b2bd34574fbc50c))
* **net:** net info masks a proxy's userinfo up to its last @, where net/http ends it ([7f47130](https://github.com/this-is-tobi/rta/commit/7f47130a8fc87507aef6dd154724b7fd919add3e))
* **net:** net listen lists Linux's UDP sockets, whose missing peer reads as 0.0.0.0 port 0 ([90a3582](https://github.com/this-is-tobi/rta/commit/90a35828e5153f3ac908df4062211248d0d922d1))
* **note:** a note cannot go under its own sub-note, and a cycle already made stays listed ([fbbf4a6](https://github.com/this-is-tobi/rta/commit/fbbf4a61e2fa7cefed69f78160ea21603efaea64))
* **note:** a note left as its own parent is not counted among its own sub-notes ([084b218](https://github.com/this-is-tobi/rta/commit/084b2186faeb74c8e83b97270d8997d0e7aabcd0))
* **note:** a note's hints name note.list and note.toggle as the surface asking calls them ([3f5964f](https://github.com/this-is-tobi/rta/commit/3f5964f3a5ba042806dfe54a02c13349878ea1b3))
* **note:** note rm counts the sub-notes it moved up in the singular when there is one ([75353d3](https://github.com/this-is-tobi/rta/commit/75353d3732223172aaaf721588a1ed6d114160d9))
* **operator:** operator status and init name their next calls as the surface asking has them ([15c0df3](https://github.com/this-is-tobi/rta/commit/15c0df34fa626b16ebaeebf08b801ab2954de8ae))
* **pkg:** a manager whose list exits non-zero is a failed row with its reason, not ok ([cc5234c](https://github.com/this-is-tobi/rta/commit/cc5234cb619d8348e2afab330ff1ad8a6785c2f4))
* **pkg:** a tool's latest release is the version in its tag, so bun-v1.1.38 is newer than 1.1.20 ([d409816](https://github.com/this-is-tobi/rta/commit/d409816fb61b2ff32019873521280c7e45c80712))
* **pkg:** a tool's upgrade takes a .tar.gz or a bare binary, and places only a program it can run ([dae5a96](https://github.com/this-is-tobi/rta/commit/dae5a9685f57e6fb82ff9aa5474575efafdb1a18))
* **pkg:** an installed pre-release is behind the release it leads up to ([c5f76b9](https://github.com/this-is-tobi/rta/commit/c5f76b9245921201edf04e67825fe5d8d1dd9bd4))
* **pkg:** npm's own failure is a failed npm row, not a package called error to install ([2669519](https://github.com/this-is-tobi/rta/commit/266951907c4de79b9741d4ea9c036cd3881c7824))
* **pkg:** pkg names its inputs and capabilities as the TUI and the CLI each spell them ([f3721e4](https://github.com/this-is-tobi/rta/commit/f3721e4e4e01d0e6b8cb3c55664dfca3474bfdd0))
* **pkg:** pkg outdated asks go only about a regular file in GOBIN, not a pipe it would wait on ([99986cd](https://github.com/this-is-tobi/rta/commit/99986cd90bc8948482eab94fc14ab4758a4eb222))
* **pkg:** pkg outdated names a broken pipx venv on its own row and grades the healthy ones ([e61ebb4](https://github.com/this-is-tobi/rta/commit/e61ebb4583ebd2da1a7d65100782c6b984de83d4))
* **plugin:** a credential grant opens only what the plugin declared, and never from the image ([73a2609](https://github.com/this-is-tobi/rta/commit/73a260923ff9cbd592858f456736c8b291caf1ce))
* **plugin:** a list argument is the last the command line takes, or the plugin is refused ([614e54c](https://github.com/this-is-tobi/rta/commit/614e54c0b20b2cfa3e7b128c8bc06bf217f02c70))
* **plugin:** a required input with a default is refused, as the default leaves it never missing ([706aaba](https://github.com/this-is-tobi/rta/commit/706aabaebc769cbe0ca28eb9cc927918cce593d8))
* **plugin:** an untrust that leaves the system root trusting a plugin says it keeps loading ([130d21e](https://github.com/this-is-tobi/rta/commit/130d21e7025da49d8a6667d00e39e2b67c81a500))
* **plugin:** install and upgrade read no manifest through a symlinked index/ directory ([e7f447c](https://github.com/this-is-tobi/rta/commit/e7f447c7ec4b799796e98e68dd9012e0948edd23))
* **plugin:** plugin index update refuses a pull that leaves the index no manifest to read ([6950f7c](https://github.com/this-is-tobi/rta/commit/6950f7cac7fe6715b40588bd0172acf067970a9e))
* **plugin:** plugin new answers with the directory it wrote and what to run next, as -o asks ([9fdd5c2](https://github.com/this-is-tobi/rta/commit/9fdd5c2907f71cf22aaba2177994694ab8486476))
* **plugin:** plugin untrust answers with what it withdrew and the record, in the format asked for ([102dc56](https://github.com/this-is-tobi/rta/commit/102dc56c6e0c9ed592f2909d851098aca537bef9))
* **plugin:** remove and prune delete a stored copy whose digest the system root trusts too ([6af0ff0](https://github.com/this-is-tobi/rta/commit/6af0ff026779395ad8cc78d5b0fc406f8e36b3a7))
* **plugin:** remove names what the system root still trusts rather than saying all trust went ([251c6d1](https://github.com/this-is-tobi/rta/commit/251c6d11e411e865538a4c39a0c7e03ba7301d95))
* **policy:** policy init answers with the file it wrote and its ceiling, in the format asked for ([d371342](https://github.com/this-is-tobi/rta/commit/d371342655c9ad1b45709499cb85ed4332df1da4))
* **policy:** policy require answers with the file it wrote and whether this directory meets it ([37b5c60](https://github.com/this-is-tobi/rta/commit/37b5c60af82eac8ca90ac6718d8c36349cb60070))
* **policy:** policy show's repository policy row names the repository's files alone ([7ec7566](https://github.com/this-is-tobi/rta/commit/7ec75667526bb417c344be7372fa573cd1b70c4e))
* **sys:** sys ps names its sort input as the surface asking gives it ([58bdd69](https://github.com/this-is-tobi/rta/commit/58bdd6925e726ded8e66dbd6bfecd0b45d120508))
* **sys:** sys ps on macOS counts another user's process as unreadable rather than idle and empty ([24b1a7a](https://github.com/this-is-tobi/rta/commit/24b1a7a99b3690b41161a35dd71be3c849cbcca0))
* **sys:** sys ps ranks processes by the CPU they used over the last 200ms, not since they started ([32fe3f1](https://github.com/this-is-tobi/rta/commit/32fe3f1cb5fdde57b73ac97a149202f5a6ffd0c9))
* **tui:** a required input with an empty default keeps a capability off the dashboard ([da16bda](https://github.com/this-is-tobi/rta/commit/da16bdae50a2869848870258290d30bd52b40d49))
* **tui:** the TUI names a capability it sends somebody to as its catalogue lists it ([2ececa1](https://github.com/this-is-tobi/rta/commit/2ececa1b5a9fa5305a596e1f9b6b27273eef4a24))


### Code Refactoring

* **plugin:** the CLI's spelling of a capability as a command line is written once ([7f6e250](https://github.com/this-is-tobi/rta/commit/7f6e250cc33f007ce8192ac66efc0aa558b70532))

## [0.27.0](https://github.com/this-is-tobi/rta/compare/v0.26.0...v0.27.0) (2026-09-26)


### ⚠ BREAKING CHANGES

* **plugin:** a required argument left out over MCP is refused as core.input.missing, not core.mcp.badargs. A required input given as empty text or an empty list is refused on every surface instead of reaching the handler, and sdktest no longer drives a capability whose WithInputs gives one that way. A required Local input nothing supplied is refused over MCP as core.input.missing before the handler runs.
* **grant:** with the guard orphaned, the "granted" section of `grant list --detail` is {"type": "table", "rows": []} to -o json and -o yaml where it was {"type": "text", "body": "guard  ORPHANED — ..."}; the "guard" section before it still carries that line.
* **git:** git diff --commit on a root commit answers its patch where it answered a sentence, and on an empty commit answers {"type": "text", "body": ""} to -o json, -o yaml and MCP where the body was the sentence; pretty output into a pipe or a file writes nothing for it.
* **audit:** audit clients --fix on a machine with nothing to fix answers -o json and -o yaml with {"type": "sections", "items": []} where it answered {"type": "text", "body": "nothing to paste — ..."}, and pretty output into a pipe or a file writes nothing. A script that read `.body` should test `.items | length == 0` instead.
* **plugin:** `rta plugin trust` with no argument and nothing waiting answers -o json, -o yaml and -o csv with the table and no rows, where it answered {"type": "keyvalue"} with "waiting" and "trusted" pairs. A script that read those pairs should test `.rows | length == 0`; `rta doctor` reports how many artifacts are trusted.
* **net:** `rta net probe` and `rta net send` against a port that sends nothing answer the "response" section with {"type": "text", "body": ""} in -o json, -o yaml and MCP, where the body explained the silence. Test the connection section's "received" or an empty body instead.
* **kv:** `rta kv env` on an empty store writes nothing to a pipe or a file, and answers -o json, -o yaml and MCP with {"type": "text", "body": ""} where the body was "# no keys stored". Test for an empty body instead.
* **note:** `rta note show` of a note with no body answers the "content" section with {"type": "text", "body": ""} in -o json, -o yaml and MCP, where the body was a sentence saying the note is empty. Test for an empty body instead.
* **kv:** `rta kv recipients` on a store with no key recipients, or with no store at all, answers -o json, -o yaml and MCP with {"type": "table", "rows": []} where it answered {"type": "text", "body": ...}. A script that read `.body` should test `.rows | length == 0` instead, and `rta kv status` says what the store is locked with.
* **grant:** an empty `rta grant list`, with or without --server or --role, answers -o json and -o yaml with {"type": "table", "rows": []} where it answered {"type": "text", "body": ...}, and with a "sections" view holding that table and a "policy" section when the team's policy suppresses grants. A script that read `.body` should test `.rows | length == 0` instead.
* **fs:** `rta fs usage --depth -1`, a `depth: -1` config value or an MCP call passing a negative depth is refused with core.input.range where it scanned without a limit. Pass 0, which is what -1 meant.
* **kv:** `rta kv tree` on an empty store answers -o json, -o yaml and MCP with {"type": "tree", "roots": []} where it answered {"type": "text", "body": "No keys stored yet ..."}. A script that read `.body` should test `.roots | length == 0` instead.
* **git:** `rta git diff` on a clean working tree answers -o json, -o yaml and MCP with {"type": "text", "body": ""} where the body was "no uncommitted changes", and pretty output to a pipe or file is empty. A script that compared the body to that sentence should test for an empty body instead.
* **policy:** policy init over an existing .rta-policy.yaml or unable to write it, and policy require when it cannot find, read or write the operator's policy file, exit 1 where they exited 2. A script that branched on exit 2 should branch on 1, or on the code.
* **init:** rta init run with no terminal, or left before it writes, exits 1 where it exited 2, and says so as core.init.terminal or core.init.aborted. A script that branched on exit 2 should branch on 1, or on the code.
* **mcp:** mcp serve exits 1 where it exited 2 when a listener cannot bind, the token file, roster or root cannot be read, the OIDC issuer does not answer, the guard is bound to another URL, or the transport fails. A supervisor that branched on exit 2 for these should branch on 1, or on the error's code.
* **install:** codec b64, hex and url --decode -o json answer decoded text holding a NUL, a control or an invisible character as sections (its value item beside a bytes item holding the hex dump), and bytes that are not UTF-8 as a text view whose body is the dump, where 0.26.0 answered a text view whose body held the bytes. A script reading .body gets null for the first; the exact value is the value item's body.
* **cli:** -o yaml, -o csv and -o md write the nine characters that reorder text (U+202A to U+202E, U+2066 to U+2069) as a backslash-u spelling, where 0.26.0 wrote the characters themselves. -o json keeps them exact: read from json any value a script compares.
* those listings, when empty, answer -o json, -o yaml and MCP with {"type": "table", "rows": []} where they answered {"type": "text", "body": "..."}. A script or agent that read `.body` to learn the listing was empty should test `.rows | length == 0` instead; -o csv prints the header row and exits 0 where it exited 2.
* **mcp:** over MCP, the operator's config and a profile's set: now apply to inputs that declare a default, as they do on the CLI. An agent's call that ran with the default now runs with the configured value, and one the CLI refuses for its configured value (a value outside the options, a path outside the server's root) is refused over MCP too. To keep agents on the default, remove the key from the config or have the agent pass the value.
* **mcp:** over MCP, a value outside a field's options is refused as core.input.option and a number outside its range as core.input.range (or core.input.type when the field has no range), not core.mcp.badargs. An integration matching core.mcp.badargs for those mistakes should match the core.input.* codes; a wrong type or an unknown argument is still core.mcp.badargs.
* **plugin:** a plugin declaring a fractional Min or Max on an Int input now fails to load. Write the bound as a whole number, or declare the input a Float.
* **sdktest:** sdktest's conformance run holds the values a test sends through WithInputs to the capability's options and its Min and Max, as the host does, so a plugin whose test sends a value outside them fails on the SDK bump alone; send a value the declaration takes.
* **profiles:** a value in the config's plugins: block outside an input's options (plugins.gen.encoding: b64), which 0.26.0 passed to the handler, is refused on every call that reads it, on every surface; `rta doctor` names each one. A listed value in another case is written as declared on the CLI and in the TUI; over MCP the published enum is matched exactly, so it is refused there.
* **plugin:** a fractional value for an integer input in plugins:, a profile or a tile's with: now refuses every call reading it instead of running truncated. Write a whole number.
* **plugin:** a value in plugins: or in a tile's with: whose YAML type differs from the declared one, such as `tls: true` on a text input or `tls: "true"` or `tls: yes` on a boolean, now refuses every call reading it with core.input.type instead of running with an empty string or false. Write it as the refusal and `rta doctor` say: quote text, and write a boolean unquoted.
* **plugin:** a number written as text in the config's plugins: block (limit: "3"), which 0.26.0 did not refuse, is refused on every call that reads it. Write it bare (limit: 3); `rta doctor` names each one.
* **plugin:** a plugin declaring Options on an Int, Float, Bool, Text, Path, Secret or SecretSlice input now fails to load. Bound a number with Min and Max, drop Options from a Bool, or declare the input a String.
* **dashboard:** dashboard add --set no longer splits on commas, so --set host=a,port=1 is one value for host rather than two inputs. Give each input its own --set.
* **cert:** cert chain, cert inspect and cert pem refuse a file holding a certificate block that is not valid PEM, where they used to leave it out and exit 0, and a damaged last block is cert.parse.failed rather than cert.file.truncated. Repair or re-export the named certificate, or remove it from the bundle.
* **gen:** gen password and gen uuid refuse --count 0 or a negative count with core.input.range, where they used to generate one value; pass --count 1, or leave --count off. A count over 1000 is refused as core.input.range rather than gen.count.toomany, so a script matching the old code should match core.input.range.
* **plugin:** a declaration whose Default falls outside its own Options or its Min and Max fails validation, so a plugin carrying one no longer loads.
* **plugin:** an Int or Float input outside its field's Min and Max is refused as core.input.range, where the host used to clamp it into the range and run.
* **plugin:** a value outside a field's Options is refused as core.input.option on every surface, a plugin's capabilities included, where it used to reach the handler; a value naming an option in another case is rewritten to the declared spelling.

### Features

* **cli:** pretty output takes COLUMNS when it is set, a pipe included ([2102ed5](https://github.com/this-is-tobi/rta/commit/2102ed5b10a53b027d16e6e1dbc4665bff91ffde))
* **codec:** codec.jwt verifies a signature against a key or secret the person gives ([8aeb37e](https://github.com/this-is-tobi/rta/commit/8aeb37ed88cb09363ecb1f63cd201a60e9564edc))
* **codec:** every JOSE token shape decodes, and codec.jwk reads keys and key sets ([31318e4](https://github.com/this-is-tobi/rta/commit/31318e47ded0b013b751f80f4c52790d1c0bbde1))
* **debug:** debug.ansi names the characters that hide themselves, and decodes tag text ([67ac437](https://github.com/this-is-tobi/rta/commit/67ac437efbbd9328230159dfb83b42a934d84cac))
* **format:** a plugin can show bytes that may not be text, the way built-ins do ([7501f19](https://github.com/this-is-tobi/rta/commit/7501f1908ce7a468e25537b3d70c9777f692f492))
* **plugin:** an empty result's sentence crosses the plugin wire ([a1ebd6b](https://github.com/this-is-tobi/rta/commit/a1ebd6b1317f43ee8057d82c343c0dba41608663))
* **plugin:** an input the CLI reads from a pipe is declared Piped, and only a built-in may be ([804c1f2](https://github.com/this-is-tobi/rta/commit/804c1f242b024463b0eb8e50fdccaf697b08a565))
* **view:** an empty page of sections carries the sentence a person is shown in its place ([d95cd8c](https://github.com/this-is-tobi/rta/commit/d95cd8cabdafb2f0d7bdc7534ed20067be95399b))
* **view:** an empty table carries the sentence a screen shows in its place ([dcaf8d3](https://github.com/this-is-tobi/rta/commit/dcaf8d30aa1eb16343b107cba390b02ece137cd0))
* **view:** an empty text or tree carries the sentence a person is shown in its place ([c2e8a9b](https://github.com/this-is-tobi/rta/commit/c2e8a9b396acc8f9b5a12fc47d285512dbd35e2e))


### Bug Fixes

* **agent:** an empty queue read with --server offers the command that answers that server ([210debb](https://github.com/this-is-tobi/rta/commit/210debbc7a5af0b340722f62a8ee6b029a5cc11b))
* an empty listing answers with its table, and says it is empty only on a screen ([e306f1d](https://github.com/this-is-tobi/rta/commit/e306f1dad51d9df96f6223bc3189ad7038917075))
* **audit:** a detail pass cut short by its deadline says so, however the ids went out ([bd760cf](https://github.com/this-is-tobi/rta/commit/bd760cf564d262b22eae4ca7bc4c07554e687e1d))
* **audit:** an advisory with no fix names the packages it is about ([b088478](https://github.com/this-is-tobi/rta/commit/b088478b408a512f80ffc038c2626fee9741ed38))
* **audit:** audit clients --fix with nothing to fix answers an empty page, and says so on a screen ([76ab207](https://github.com/this-is-tobi/rta/commit/76ab20703988db5290106b15a1c802ead98e272e))
* **cert:** a certificate that does not parse is placed in its file ([332f8c7](https://github.com/this-is-tobi/rta/commit/332f8c7f6a8b42fcea3287bbe28e032b72212ea1))
* **cert:** a damaged certificate block is refused wherever it sits in the file ([ca73fc3](https://github.com/this-is-tobi/rta/commit/ca73fc369614c583b4fa3fd191ce0555a97989f4))
* **cli:** -o csv marks every line of a note with "#", not only the first ([e51d634](https://github.com/this-is-tobi/rta/commit/e51d6340438227f3ef036adc22c4a8ee00ca4f10))
* **cli:** -o csv of an empty result is its header row alone, whatever its shape ([91e8edd](https://github.com/this-is-tobi/rta/commit/91e8edd308346370b7e31da55431c8d9b9dcdf8a))
* **cli:** -o csv reports what a table could not read, beside its row count ([959e8ab](https://github.com/this-is-tobi/rta/commit/959e8ab35b6bdf1b926521eef960ba92645977b1))
* **cli:** -o csv writes every result, so a write that landed never exits 2 ([3c9dc01](https://github.com/this-is-tobi/rta/commit/3c9dc0170ca8f3eae7d90aaf73d52f1aaa6eaa71))
* **cli:** -o md draws an empty result's sentence as its own lines, block syntax escaped ([ba39bef](https://github.com/this-is-tobi/rta/commit/ba39bef29d6813cbf1c669c5767f5f75243a6111))
* **cli:** -o md escapes a backslash, so one in the data cannot undo the escape after it ([8dc7471](https://github.com/this-is-tobi/rta/commit/8dc74717e39abbf20318f78b2e243cd233c1da83))
* **cli,tui,grant:** "n of total" counts agree with the total, so one row is one row ([79f9b8a](https://github.com/this-is-tobi/rta/commit/79f9b8ae1a4361482f98c4b452156428bce17977))
* **cli:** a default output format nothing renders is refused as core.output.invalid, before a write ([f87db34](https://github.com/this-is-tobi/rta/commit/f87db34e61f4bcf5be31b36e1a8bc7ca9d9f349d))
* **cli:** a non-breaking hyphen in the data is drawn as itself, not as "-" ([625b8df](https://github.com/this-is-tobi/rta/commit/625b8df3cf5aa6338b52990288236787be483fc8))
* **cli:** a tab in an error survives -o yaml, as it does in a result ([d3c99f7](https://github.com/this-is-tobi/rta/commit/d3c99f7eb590bbbfc04675123b8a6a80c82d7b19))
* **cli:** a table drawn as records says it continues and what it could not read ([31140d8](https://github.com/this-is-tobi/rta/commit/31140d8886ff9d51b5d0a6525ef06fbf8218d298))
* **cli:** a table just wider than the terminal is shrunk, not cut at the edge ([6f275a8](https://github.com/this-is-tobi/rta/commit/6f275a84867103a06b3b13622b8fd613cb4db1c7))
* **cli:** a value laid out in lines moves under its key rather than break ([8263bea](https://github.com/this-is-tobi/rta/commit/8263bea3ac729eba52f23f28993a6cddc54be681))
* **cli:** a wrong command line is refused as core.usage, in the format asked for ([0b5fbfc](https://github.com/this-is-tobi/rta/commit/0b5fbfcf6b211d082425588f2b9beff1293a2c10))
* **cli:** an empty listing's sentence is drawn on a screen and in md, never into a pipe ([288eb87](https://github.com/this-is-tobi/rta/commit/288eb87ae57909bef158fdc3e74d3c487aa5ee94))
* **cli:** an exported RTA_OUTPUT holds over a config file that does not parse ([db4223f](https://github.com/this-is-tobi/rta/commit/db4223f74f2614962011db398fc1683f6c914c81))
* **cli:** cobra's completion command refuses a wrong argument as core.usage, like every group ([20e49d1](https://github.com/this-is-tobi/rta/commit/20e49d1df2a20855e9855f772b69e74c2d68cf64))
* **cli:** every command renders with options built in one place, Screen and csv notes included ([f121e0f](https://github.com/this-is-tobi/rta/commit/f121e0ff1bea074ffce418b2bbeafae347fc5455))
* **cli:** every shell completion drops a deceptive value and cleans its description ([875ee33](https://github.com/this-is-tobi/rta/commit/875ee33625c73529e2e58a3074df391ee0a915de))
* **cli:** rendered markdown keeps its colour and honest links, and nothing else ([05eee4e](https://github.com/this-is-tobi/rta/commit/05eee4eed80b13a4af3a727171d3fe7e73a96e7e))
* **cli:** shell completion offers no value that draws as something else, and cleans a description ([7a75ebc](https://github.com/this-is-tobi/rta/commit/7a75ebcc368ece241f134e44790eb396c2a21a4b))
* **codec:** a check costs a bounded amount, and stops when its caller has gone ([fc76601](https://github.com/this-is-tobi/rta/commit/fc76601140c5a652ac53ad621725e3de24cff658))
* **codec:** a decode keeps its exact bytes, and hex and base64 read only what they say ([a721e9c](https://github.com/this-is-tobi/rta/commit/a721e9cf5511adb6c7f85667f84d95dad546cd7d))
* **codec:** a JSON JWS whose signatures disagree about b64 is refused, not read one way ([b3d8b32](https://github.com/this-is-tobi/rta/commit/b3d8b32b984d7fc1eee16c7c097b8e20f567aa8d))
* **codec:** a JWE with alg dir is said to use the shared key itself, not to agree one ([be0b020](https://github.com/this-is-tobi/rta/commit/be0b020e11b7ed53a7a8a7daabec129f111e8c20))
* **codec:** a key crypto/rsa refuses is refused as the key, not reported as a tampered token ([360e4da](https://github.com/this-is-tobi/rta/commit/360e4da8befd1393e865afc08df14d2af4b9f352))
* **codec:** a key no verifier accepts is hinted as the problem, not sent to look at its size ([446785a](https://github.com/this-is-tobi/rta/commit/446785a5c77c82f426ba0bb78ed83acd260b17fb))
* **codec:** a key set in the secret file is refused, saying the file takes the one oct key ([5138e91](https://github.com/this-is-tobi/rta/commit/5138e91408a0aab0b971ab05fd9d1502d9417094))
* **codec:** a key skipped for what it declares is hinted at its declaration, not its size ([837b3fb](https://github.com/this-is-tobi/rta/commit/837b3fb9c3e2199e0554e14c6965697408ce801a))
* **codec:** a key's page and a verdict say which key, and why it could not be used ([9b5e1a1](https://github.com/this-is-tobi/rta/commit/9b5e1a182ebb944fb13a3f19594f1f221f465ec7))
* **codec:** a one-line PEM whose footer comes before its body is read, not a crash ([c5f281e](https://github.com/this-is-tobi/rta/commit/c5f281e34f1728be1f1ee6125864ee7495e92384))
* **codec:** a PEM key handed to codec.jwk is sent to codec.jwt, and a certificate to cert inspect ([b381d21](https://github.com/this-is-tobi/rta/commit/b381d210c3e6ab22a85c8204d533268c613c4038))
* **codec:** a private key is measured before it is parsed, and one call reads at most 32 ([1045e08](https://github.com/this-is-tobi/rta/commit/1045e081fb045f0c29003efbda1e6f1a1b2b376e))
* **codec:** a public key saved with a byte-order mark or in UTF-16 is never a secret ([d65cd06](https://github.com/this-is-tobi/rta/commit/d65cd061e1da7207ee764771262c235b9524390d))
* **codec:** a refusal names codec.jwt's key as the surface asking shows it, not as a flag ([b38e1d2](https://github.com/this-is-tobi/rta/commit/b38e1d205eb3f08fb41e0d38399b993298a315d6))
* **codec:** a refused key or token is told what to change, on every surface ([9b66237](https://github.com/this-is-tobi/rta/commit/9b662372853f081fa63c386df6232a24741a4703))
* **codec:** a secret file holding only whitespace is refused as holding no secret ([0320b1b](https://github.com/this-is-tobi/rta/commit/0320b1b8e484cb5f5f40e735068f6cc265d057c0))
* **codec:** a secret saved with a byte-order mark or in UTF-16 is also read as its text ([ac3cf5c](https://github.com/this-is-tobi/rta/commit/ac3cf5c62f2dc2b2191c03735145230aae131fcd))
* **codec:** a shared secret reaches codec.jwt only from a file, and no key stands in ([13efda8](https://github.com/this-is-tobi/rta/commit/13efda89c02628427c4dc2c2e56b4f6713773259))
* **codec:** a usable key is used whatever sits beside it, a signing key included ([0f28cc5](https://github.com/this-is-tobi/rta/commit/0f28cc5c57badf4c6a1d9dc3207a366ddf713c9e))
* **codec:** an oct key in the secret file is held to its use, alg and key_ops ([e7f32f4](https://github.com/this-is-tobi/rta/commit/e7f32f4cd150a3aadea81de281d4f1ce9cd4ec6a))
* **codec:** an RSA key under 2048 bits is named beside its verdict from PEM, as from a JWK ([d658ec7](https://github.com/this-is-tobi/rta/commit/d658ec73035d17f0d28d34e876d9300318977899))
* **codec:** codec.jwt names what a strict JOSE parser would refuse or read otherwise ([9daa65b](https://github.com/this-is-tobi/rta/commit/9daa65b6d0595a3575e1eeb4b254bac3158c9b4a))
* **codec:** codec.jwt's description offers a secret file only as the terminal's ([7880527](https://github.com/this-is-tobi/rta/commit/7880527f51fa72965916a330664060549fe4f20a))
* **codec:** decoded bytes are shown, hex and base64 come in as they are copied ([52962cd](https://github.com/this-is-tobi/rta/commit/52962cd851dd29220b83eaed5d78927847d67ae6))
* **codec:** every reading of the secret file is checked for a public key ([d0df2b5](https://github.com/this-is-tobi/rta/commit/d0df2b5f50739c280b15de2c596ea3d6ca29ec58))
* **codec:** reading nested JSON costs what the input does, whatever its names ([3e95a4c](https://github.com/this-is-tobi/rta/commit/3e95a4ccbef09b3cb2fe188a046153f2c1afc312))
* **codec:** the package doc and the description say what codec.jwt reads and checks ([3dea1af](https://github.com/this-is-tobi/rta/commit/3dea1af25248cb9fd0e889e3d06eb22359e42e7e))
* **codec:** the pure transforms say they are idempotent ([22d2af8](https://github.com/this-is-tobi/rta/commit/22d2af86ce8718acdcc72b08f355bac6d78bf95f))
* **dashboard:** a credential a tile cannot hold is refused without a hint to set one ([13542af](https://github.com/this-is-tobi/rta/commit/13542aff5c7cb39c8414b59a7ca3a0f2a6d07473))
* **dashboard:** a tile and a TUI form ask for an input only the CLI reads from a pipe ([7a96087](https://github.com/this-is-tobi/rta/commit/7a96087077189dc4863cfca7d6b116ac3845939f))
* **dashboard:** a tile is refused a credential, and an option is written as declared ([898368b](https://github.com/this-is-tobi/rta/commit/898368b2bea1e1ff40ff220fc9ebe28aa14aa9eb))
* **dashboard:** add refuses a --set every run of the tile would refuse ([eeeb389](https://github.com/this-is-tobi/rta/commit/eeeb3892fd2c7d1aa77969814f091868aef0c1f5))
* **dashboard:** dashboard add --set takes a comma as part of the value ([a5668d2](https://github.com/this-is-tobi/rta/commit/a5668d2b2f83d8aee3a49c25dc297abe2c997ee5))
* **dashboard:** the way back dashboard rm prints pastes as the tile it removed ([e139aa9](https://github.com/this-is-tobi/rta/commit/e139aa9b54b84b89586aa67d98e57dbfee9affb4))
* **debug:** a pipe is read up to a bound, through one stdin reader shared with keys ([496a65e](https://github.com/this-is-tobi/rta/commit/496a65eb379a5f9f9d737ee8a7ddea13d34623bd))
* **debug:** a raw 8-bit C1 byte is named as its UTF-8 form is ([2c6adce](https://github.com/this-is-tobi/rta/commit/2c6adce8752970facc9da06fccdb280d23766f74))
* **debug:** a sequence the input ends inside, or cut short, is explained as incomplete ([19751c4](https://github.com/this-is-tobi/rta/commit/19751c433c803e6784e497a96b354fffe81db656))
* **debug:** a sequence with more than 32 parameters is explained, not a crash ([c64873e](https://github.com/this-is-tobi/rta/commit/c64873ec8914bcbdf5df2419a2d675197eb0ba3a))
* **debug:** a title or link target is shown escaped, like the sequence carrying it ([541d705](https://github.com/this-is-tobi/rta/commit/541d705355f3b93cc190feac776d8c00c76fc73a))
* **debug:** an 8-bit sequence is explained as one, and a run of variation selectors decoded ([82e09a3](https://github.com/this-is-tobi/rta/commit/82e09a37f09190e9283a8634e7a7a28662bcea4d))
* **debug:** an osc is named by the number it carries, and one with none says so ([c3de614](https://github.com/this-is-tobi/rta/commit/c3de61408b9755744779e351dcd119e5589c9e07))
* **debug:** debug.ansi's empty-input hint names the argument off the CLI, not a pipe ([f576128](https://github.com/this-is-tobi/rta/commit/f5761284246f6895afe83d0a7b5521aa92f2fb16))
* **doctor:** a profile naming an installed, unapproved plugin says to trust it, as profile list does ([fcbae34](https://github.com/this-is-tobi/rta/commit/fcbae341a2209a2adfa420e72ee07f1ca430a0d2))
* **explain:** the card names an input's range beside it ([e5b2a83](https://github.com/this-is-tobi/rta/commit/e5b2a83abcadd0a37dc5b0061b79924d3ee28930))
* **format:** an instant centuries away is counted in years, and a named year 1 is not "never" ([0482608](https://github.com/this-is-tobi/rta/commit/0482608d6c419a8cdf1604e46c162d8f1e48d84a))
* **format:** plain text is told from binary, and the rest is left to the renderer ([925afbc](https://github.com/this-is-tobi/rta/commit/925afbc7c2ce27c6f26a2744e9c0d01ec94b8b40))
* **fs:** fs usage of an empty directory says it is empty on a screen ([69c5536](https://github.com/this-is-tobi/rta/commit/69c5536f8fd86d63b5a5f28c50cd39724bcc0abe))
* **fs:** fs usage takes a depth of 0 or more, and refuses a negative one ([f34dccf](https://github.com/this-is-tobi/rta/commit/f34dccf508feee0ff68075625e573acb99764135))
* **gen:** a count outside 1 to 1000 is refused, not turned into one value ([8a3a5f8](https://github.com/this-is-tobi/rta/commit/8a3a5f83b7e8b7c1f4b15405d70f1822d8e7f9ef))
* **gen:** a length of zero is refused, not turned into one character ([14b6e72](https://github.com/this-is-tobi/rta/commit/14b6e721f5b572dcc4cd56e93098f90ada1a2f1f))
* **git:** a commit's diff reads a bounded amount, per file and in all, as the worktree's does ([d2c162e](https://github.com/this-is-tobi/rta/commit/d2c162e1d0ba25ac147165022aa6aeb9c95df745))
* **git:** git diff --commit shows a root commit's files added, and an empty commit as no patch ([c3a2c4c](https://github.com/this-is-tobi/rta/commit/c3a2c4c7b32dc52c69e8279678ddf0f9b6061b5f))
* **git:** git diff on a clean tree is an empty patch, and says so on a screen alone ([9767eb9](https://github.com/this-is-tobi/rta/commit/9767eb9fa3ecfb1f05afe147e48a0cda6fc5842b))
* **grant:** an empty grant list answers with its table, here and with --server ([d96075a](https://github.com/this-is-tobi/rta/commit/d96075a8190f724e93cd3b047ed4b1ce88131654))
* **grant:** grant list --detail states the guard once, in the section that leads the page ([d8c0f61](https://github.com/this-is-tobi/rta/commit/d8c0f6174c0fa6068ea9ae316d8bd42cf0b67e97))
* **grant:** grant list --role that matches no grant says so, not that no grant stands ([38081ab](https://github.com/this-is-tobi/rta/commit/38081ab432ea6fadb510c884452fb04c5656b76e))
* **grant:** the roster says when a server on another build will decide it ([1cfc289](https://github.com/this-is-tobi/rta/commit/1cfc289451e2aa3e3fef2c90681eb6a9ab01c1e4))
* **http:** a HEAD response's size is the length it declares, not the body it cannot have ([1b59c21](https://github.com/this-is-tobi/rta/commit/1b59c21c2de5fb3aa930332e0d2793789e484a38))
* **http:** a JSON body is indented only when its layout stays within four times its size ([059a5c5](https://github.com/this-is-tobi/rta/commit/059a5c52abb99b375acfac1d4b453e1576fee32b))
* **http:** a JSON body is shown as the server sent it, and a binary one is dumped ([01141f4](https://github.com/this-is-tobi/rta/commit/01141f44c359dd1b03faa2b64e4b81d7e7135259))
* **http:** a JSON body that is not UTF-8 is dumped, as any other body that is not text is ([e930b02](https://github.com/this-is-tobi/rta/commit/e930b028d7d8573a61b4ca4d077b6484475d28fb))
* **http:** http.head's summary names what it shows, not the headers it leaves out ([85deffc](https://github.com/this-is-tobi/rta/commit/85deffc5d71d63f45a217a47ee7cd238dfcc92f4))
* **http:** the size is the response's, and how much of the body is shown is said beside it ([236c9c4](https://github.com/this-is-tobi/rta/commit/236c9c418971d9e14ed2aff315ecb291b45da18f))
* **init:** init with no terminal, or a wizard left, is a coded refusal in the format asked for ([16c8eea](https://github.com/this-is-tobi/rta/commit/16c8eea193f3cdd753870494d5c57fd724626824))
* **init:** the wizard offers no tile an input read from a pipe would leave empty ([dd70f91](https://github.com/this-is-tobi/rta/commit/dd70f910725cdc56151581dd5ef8732dfb8b33bf))
* **kv:** kv env of an empty store exports nothing, and says so on a screen ([508cbe2](https://github.com/this-is-tobi/rta/commit/508cbe26891e1edff8a989d9f795825ae6e39acf))
* **kv:** kv recipients with no key to list answers with its table ([31141dc](https://github.com/this-is-tobi/rta/commit/31141dcd03beea215331f73fc11cbcda108de4ce))
* **kv:** kv tree of an empty store is a tree with no roots, and says so on a screen ([a68efd2](https://github.com/this-is-tobi/rta/commit/a68efd2a466628922eadc5a5fbcd2526409743c7))
* **mcp:** a config value the input guard refuses gives the grant use back, and reads as refused ([ecd61f0](https://github.com/this-is-tobi/rta/commit/ecd61f0164691248ddb020f1a73968b04980f153))
* **mcp:** an argument outside its options or range gets the CLI's refusal, before the gate ([c439030](https://github.com/this-is-tobi/rta/commit/c4390309001d19ff5d43baa8004d4a99d0630c58))
* **mcp:** an input only the CLI reads from a pipe is required over MCP, as its description says ([cd258f4](https://github.com/this-is-tobi/rta/commit/cd258f45be8ab4dcca3851c3ade7bc218623ba16))
* **mcp:** config and a profile's set: apply to an agent's call, and the gate sees what runs ([72aeddc](https://github.com/this-is-tobi/rta/commit/72aeddc5c103e8b4dd83a2649b2a42b1762e25ac))
* **mcp:** every refusal mcp serve makes before it serves is coded, in the format asked for ([f5c2a3a](https://github.com/this-is-tobi/rta/commit/f5c2a3a7bf4c10d700090aa0943562d9229a23ad))
* **mcp:** mcp install refuses --global for a client it cannot scope as core.usage, in -o's format ([2b25716](https://github.com/this-is-tobi/rta/commit/2b2571677fd8a9d0d3e346eb681a4deaa6be6726))
* **net:** a port that said nothing answers with an empty response, and says why on a screen ([5bb95f7](https://github.com/this-is-tobi/rta/commit/5bb95f71b92c68410c9e3ce8600caa162076cd44))
* **net:** net send met by silence says to wait longer, not to run net send again ([269b19c](https://github.com/this-is-tobi/rta/commit/269b19c30a1594e5cc9d0d12084d88657273c44f))
* **note:** note show of an empty note has an empty body, and says so on a screen ([4d46e66](https://github.com/this-is-tobi/rta/commit/4d46e66ca8b4ad21792bc6fed45085edbaab6864))
* **plugin:** a bound declared as 1e6 is written 1000000, the way it is typed back ([ec48f83](https://github.com/this-is-tobi/rta/commit/ec48f83889a7d81c83be3e7d2761f6854c2c3eb4))
* **plugin:** a config refusal names the heading it was read under, and an override that exists ([8f60de4](https://github.com/this-is-tobi/rta/commit/8f60de47bfcce3cdb4ac5178167a264f5b70c0bb))
* **plugin:** a default outside its own range fails validation ([8b3177f](https://github.com/this-is-tobi/rta/commit/8b3177ffe66bf6cbe35d23e85e9ceabb524a4994))
* **plugin:** a fraction is not read as a whole number, from a file as from a flag ([2490b83](https://github.com/this-is-tobi/rta/commit/2490b835b5d65bf489d1527300006629415197ac))
* **plugin:** a key several capabilities read is held to every one of them ([5a32d78](https://github.com/this-is-tobi/rta/commit/5a32d786ac0cf4bafa419ac70ab0613a38a3f042))
* **plugin:** a key written with no value is reported as setting nothing ([475d219](https://github.com/this-is-tobi/rta/commit/475d219ca3b00a81897860770c545ad091e66217))
* **plugin:** a number from config or a profile is held to each capability's range ([26ce22a](https://github.com/this-is-tobi/rta/commit/26ce22aff67717828fb2773987624b40e739a3e0))
* **plugin:** a number no accessor can read is refused, not run as zero ([d72fd6e](https://github.com/this-is-tobi/rta/commit/d72fd6e4efdc6672e31d69df076f05788536868f))
* **plugin:** a number written as text is hinted with a number its input takes ([ef12037](https://github.com/this-is-tobi/rta/commit/ef12037e17929400172ee7d673b743dc1fce41ef))
* **plugin:** a number written as text is refused as text, and told how to write it there ([9a31d5c](https://github.com/this-is-tobi/rta/commit/9a31d5c848cc97fa17d8dc48f9afe6b7a16981e4))
* **plugin:** a Piped input with Options is refused, since the piped text never meets the set ([e4b01b0](https://github.com/this-is-tobi/rta/commit/e4b01b02d95662fa436994c608c60cc149ab09fe))
* **plugin:** a required input with no value is refused before the handler, on every surface ([820759e](https://github.com/this-is-tobi/rta/commit/820759ea5fed26d1cedbb2c9fe9d44c17d77f397))
* **plugin:** a value of a shape its input cannot read is refused, whatever its type ([2428171](https://github.com/this-is-tobi/rta/commit/2428171e7fa75a685295d47c7057121164973000))
* **plugin:** a whole number json spells as 5.0 or 1e2 is read as one, however it was decoded ([165e228](https://github.com/this-is-tobi/rta/commit/165e228975294f26f79712ed284e011b7e732afc))
* **plugin:** an integer input's min and max are whole numbers ([d3af8f7](https://github.com/this-is-tobi/rta/commit/d3af8f77ece05b2261c797ef0a4ba6aad813054e))
* **plugin:** an out-of-range number is refused, not moved inside the range ([793f335](https://github.com/this-is-tobi/rta/commit/793f3351aefa672880bdbd75bc577afa1dc465da))
* **pluginhost:** a plugin's stderr reaches the terminal with every character it acts on escaped ([c2162d3](https://github.com/this-is-tobi/rta/commit/c2162d38e1a5b4c1795f6a8dda7b3ebba86ca0f9))
* **plugin:** options are declared on text alone, and a number bounds itself with min and max ([6d1d70a](https://github.com/this-is-tobi/rta/commit/6d1d70aa6adbc558f1afc65f6083e8037f2271a9))
* **plugin:** options are held on every input type, in the spelling they are declared ([3f104bf](https://github.com/this-is-tobi/rta/commit/3f104bffe232db9dd76cb0432312278ee1af5bcb))
* **plugin:** plugin trust with nothing waiting answers with its table, and says so on a screen ([f619bb3](https://github.com/this-is-tobi/rta/commit/f619bb36ee021f26849393a0728cc599e0a603a3))
* **plugin:** the conformance suite holds inputs to the check the host runs ([02367cd](https://github.com/this-is-tobi/rta/commit/02367cd411267b05f60e4d5eda88220b99a36b1a))
* **plugin:** the host holds every value to its field's Options, on every surface ([f19f766](https://github.com/this-is-tobi/rta/commit/f19f76646c29c11f75f37d6acf521737614dce26))
* **policy:** policy init and require refuse with a code, in the format asked for ([3fcf3d7](https://github.com/this-is-tobi/rta/commit/3fcf3d7ce61a275462623bc3fef6ce5d7df767da))
* **profile:** a colour that is not a colour is noted, and the profile stays usable ([a3210dc](https://github.com/this-is-tobi/rta/commit/a3210dcd4c4cafcc01aee1c8d16b8c5622f53242))
* **profile:** a profile's set: is held to every capability reading its key ([a51009a](https://github.com/this-is-tobi/rta/commit/a51009ae4558fdcbabeafc0b6482054896dbc7bf))
* **profile:** a set number no capability accepts is noted by profile list, not called ok ([3010cd8](https://github.com/this-is-tobi/rta/commit/3010cd83bb54b642585f7fd16978edc1ef046e27))
* **profile:** an empty profile list carries its sentence on the table, like every listing ([d6781c2](https://github.com/this-is-tobi/rta/commit/d6781c24c54ae52d62b14210dcf109123673bf56))
* **profile:** an empty profile list says what would fill it, and stays a table to a parser ([005f074](https://github.com/this-is-tobi/rta/commit/005f07429e11f01aad47b948517054aabf0a181c))
* **profile:** profile set --dry-run previews a new profile with the provenance its write gets ([26faf66](https://github.com/this-is-tobi/rta/commit/26faf663a135de700ac63e854719419f927004f4))
* **profile:** profile set --dry-run says it would create or update, not "would created" ([24d5922](https://github.com/this-is-tobi/rta/commit/24d5922b5eaf232cc91b57b525495d044db42932))
* **profile:** profile set hints a value the key takes, and names the key as it was typed ([647b73a](https://github.com/this-is-tobi/rta/commit/647b73aaccaf16df1e51a204cc946edea3b2a20c))
* **profile:** profile set refuses a value every call through the profile would refuse ([6bdfc80](https://github.com/this-is-tobi/rta/commit/6bdfc80ff166cb90cc76fe3ca9bfef770372e572))
* **profile:** use --off says what it switched off ([1dccc45](https://github.com/this-is-tobi/rta/commit/1dccc4531ff1405160c3bf8b500d68297122cf4c))
* **sdktest:** a default the host reads is not reported as a conformance failure ([cec0a4e](https://github.com/this-is-tobi/rta/commit/cec0a4e20dde6c42365f8ba6ba81463ab03d1721))
* **sdktest:** a plugin's views are rendered as a terminal draws them, not only into a pipe ([32793cf](https://github.com/this-is-tobi/rta/commit/32793cf1d80a70788922594d234718f4987a2e2c))
* **textclean:** a byte that is not UTF-8 is drawn as U+FFFD, not passed on as it came ([31da5a7](https://github.com/this-is-tobi/rta/commit/31da5a7c8d490e9852d7bf0239c615be4c2275fc))
* **textclean:** a character that reorders text is spelled out where a person reads it ([3ffd18a](https://github.com/this-is-tobi/rta/commit/3ffd18abc503f50a0d08dfa79dd1303007288609))
* **time,agent:** a date that does not exist says which part of it does not ([9389a06](https://github.com/this-is-tobi/rta/commit/9389a061b900423907a9f005d2469a363cc10a86))
* **toolcall:** an enum miss is hinted with the enum, not with the type ([95e5a88](https://github.com/this-is-tobi/rta/commit/95e5a8899c832f8a0f2ad082cb4f087d9903fa45))
* **tui:** a form box holds a number to its range as it is typed ([9fce4d8](https://github.com/this-is-tobi/rta/commit/9fce4d816cc68da124cd251caf60314c989d1c84))
* **tui:** a picker keeps a config value outside its options, so the run is refused as on the CLI ([41d13ff](https://github.com/this-is-tobi/rta/commit/41d13ff47468a07650b98d8b4bebfc78d08d44f3))
* **tui:** a profile naming an installed, unapproved plugin says to trust it, not that it is missing ([3457630](https://github.com/this-is-tobi/rta/commit/3457630adf9374013c0ea6fd3e88859adeff8cb6))
* **tui:** a refused config value names the pinned heading it was read under, as the CLI does ([6ee5e02](https://github.com/this-is-tobi/rta/commit/6ee5e02e48fa1fde9b192196b67e22e8b0de7479))
* **tui:** a required list picked from options is not submitted with nothing picked ([4fc3621](https://github.com/this-is-tobi/rta/commit/4fc3621461863b66344ef920a959da5823e2eb81))
* **tui:** a TUI stopped by a signal exits cleanly, and any other failure is coded ([4658d51](https://github.com/this-is-tobi/rta/commit/4658d51ef1f6f7f89b2dca70301fa86a9361ff20))
* **tui:** an empty listing's pane is headed by its sentence, not by "0 of 0 rows" ([de08563](https://github.com/this-is-tobi/rta/commit/de085639a8948e9b2a5e59cc5a432f512e887042))
* **tui:** the footer draws a flash cleaned, and cluster completion offers no name that deceives ([ae99928](https://github.com/this-is-tobi/rta/commit/ae99928fe6a9401b08db88c628a17a0a53ab6179))
* **tui:** the footer says remove over a tile H would withdraw, not hide ([c1c611f](https://github.com/this-is-tobi/rta/commit/c1c611f4b546fab486cb78fb0783e568d5505872))
* **tui:** the profile panes draw what the config file says cleaned, under a band as in its name ([f443a0c](https://github.com/this-is-tobi/rta/commit/f443a0c553a676e5d75569a3d15adb16cece0374))
* **tui:** the profile panes mark warn and say why an environment runs otherwise than written ([7e8a5d1](https://github.com/this-is-tobi/rta/commit/7e8a5d18d8e65ef7a88f3f5478a3198d68094715))
* **view:** an empty collection in json, yaml and MCP output is [], never null ([2f7be41](https://github.com/this-is-tobi/rta/commit/2f7be414d0df4310cee73d2c7e078b76107259fc))
* **view:** json output escapes what a terminal acts on and encoding/json leaves raw ([5af97e7](https://github.com/this-is-tobi/rta/commit/5af97e7141b5c354430a1a4f2c96e3a6aee40463))
* **view:** json output keeps &lt; &gt; and & as they are written, at every depth ([291d77c](https://github.com/this-is-tobi/rta/commit/291d77c64356728e3b12ac8732c915a5bcccc1f9))


### Code Refactoring

* **format:** one byte count, whatever integer the caller is holding ([b672c31](https://github.com/this-is-tobi/rta/commit/b672c31282abafe67190f5c932fe10ed1fd0973f))
* **kv:** the recipient comparison is slices.Equal ([fd12c07](https://github.com/this-is-tobi/rta/commit/fd12c077f98ee23a9e7569f76d0f7b6f2e8be01e))


### Documentation

* **cli:** the output formats say json is the one exact format ([0fbe689](https://github.com/this-is-tobi/rta/commit/0fbe68956c16500e773ef5d75aeae83efddd9ccc))
* **install:** an upgrade is checked with rta doctor, which names what the new binary refuses ([30f5cbb](https://github.com/this-is-tobi/rta/commit/30f5cbb6e93c3c2d44eccd76973b7ad7a9c5991a))
* **profiles:** the refusal lists name the option and range checks, with their codes ([fec1ccc](https://github.com/this-is-tobi/rta/commit/fec1ccc8fcfb6945d02180651e770e6417a97d07))

## [0.26.0](https://github.com/this-is-tobi/rta/compare/v0.25.0...v0.26.0) (2026-09-22)


### Features

* **plugin:** `rta plugin prune` drops the stored versions nothing runs ([e892971](https://github.com/this-is-tobi/rta/commit/e892971b3e02c3ebffae612a99f3d3e8e244eda3))
* **sdk:** plugin.ExpandHome, so a plugin need not carry its own tilde rule ([2661ac6](https://github.com/this-is-tobi/rta/commit/2661ac67870b77c5c92fc40f5ead8b797f527b45))
* **tui:** + on a catalogue row or a search match adds the tile, asking which connection ([12d15c5](https://github.com/this-is-tobi/rta/commit/12d15c5f38865e79c84cb1e402e859f2c0b9a1b6))


### Bug Fixes

* **atomicfile:** wait out a read Windows refuses while another handle is on the file ([e3f9bcc](https://github.com/this-is-tobi/rta/commit/e3f9bcc98af99b4f8ec50994e4302f60ba9d7d21))
* **audit:** bound the kube audits' wait on kubectl's pipes, and never print a base URL's credential ([97e24d3](https://github.com/this-is-tobi/rta/commit/97e24d3f345eba1cac162382632411868a9d34bf))
* **git:** a changed file over sixteen megabytes is named in the diff rather than read whole ([ec0ead3](https://github.com/this-is-tobi/rta/commit/ec0ead35300cd10cd81ae6e4e1256dd076e4a51e))
* **keys:** a comment may not carry a line break, and a piped phrase is read up to a bound ([f18802c](https://github.com/this-is-tobi/rta/commit/f18802ced1fae5561070b3e8bcbaf59e5a085c97))
* **pkg:** go tools under cmd/ are checked against their module, an orphan cannot wedge a listing ([47e60b0](https://github.com/this-is-tobi/rta/commit/47e60b08dc88ac0aee7d7e7e4c78c7254d2e5adc))
* **plugin:** the hint about further unreadable indexes counted them twice ([72586af](https://github.com/this-is-tobi/rta/commit/72586af0f9e9475104970138036940c982f5d137))
* **tunnel:** name a missing credential plugin, end a cancelled forward gently, keep -- on listings ([01bf6ab](https://github.com/this-is-tobi/rta/commit/01bf6ab4993f0f3d25b5301438f4d34fbce7a9d4))


### Performance Improvements

* **pluginhost:** hash every installed plugin at once, so a dozen cost one ([6870333](https://github.com/this-is-tobi/rta/commit/6870333d8638e96837a98367eba6f2f68544a5e6))

## [0.25.0](https://github.com/this-is-tobi/rta/compare/v0.24.0...v0.25.0) (2026-09-21)


### Features

* **cli:** rta dashboard add, rm and list write the tiles the automatic set leaves out ([e838614](https://github.com/this-is-tobi/rta/commit/e838614993033bac38dbe54a5734cc8a2c5dbd27))
* **cli:** rta dashboard hide and unhide, and add expands over a profile's connections ([9bd08c7](https://github.com/this-is-tobi/rta/commit/9bd08c73f79bcce57c4f8cef6b70a3c01e31d18f))
* **config:** add: joins tiles to the automatic set, and a tile pins to a profile ([036e876](https://github.com/this-is-tobi/rta/commit/036e87635eef359962a1bec838dd374599ed90c9))
* **tui:** a pinned tile runs against its own profile, named on its panel ([6ec25ab](https://github.com/this-is-tobi/rta/commit/6ec25abfef27534a9da4cbb9935d49a5b3059c36))
* **tui:** a tile over a profile with several connections is one panel per connection ([9ed1157](https://github.com/this-is-tobi/rta/commit/9ed1157c54e9a5dc1bada1799b6974cb6ebd0b03))


### Bug Fixes

* **cli:** dashboard hide covers an expanded automatic tile, add refuses a twin of one already there ([af9e065](https://github.com/this-is-tobi/rta/commit/af9e0653396cd02bd5281d5372888430060a3d60))
* **tui:** an expanded entry moves as one, hides on a stated list, and takes only its own answers ([b8828a8](https://github.com/this-is-tobi/rta/commit/b8828a87484d6858f737bdbc9753a2bf00c42a46))
* **tui:** the tick reads the config once for every pin, and a pinned profile that changed rebuilds ([1bd0263](https://github.com/this-is-tobi/rta/commit/1bd0263832d63c4d9b8d8e9d73de4868e7a884da))

## [0.24.0](https://github.com/this-is-tobi/rta/compare/v0.23.0...v0.24.0) (2026-09-20)


### ⚠ BREAKING CHANGES

* **eol:** eol.watch entries are product@cycle, and product/cycle, which earlier releases accepted, is refused with the entry named. A `plugins: eol: products:` list needs its slashes replaced by @.

### Features

* **audit:** audit.kube.eol grades a cluster's versions against endoflife.date ([b014d83](https://github.com/this-is-tobi/rta/commit/b014d83d966742c2ee6d0317154f637b82f04ad6))
* **eol:** a cycle can be a range, and a watch entry is product@cycle ([ba5a84f](https://github.com/this-is-tobi/rta/commit/ba5a84fa1e60499f6d4c3d323f9d0b2356c711f8))
* **explain:** the card says what the dashboard does with a capability ([be12236](https://github.com/this-is-tobi/rta/commit/be1223688fe69311a7b4283e2d9caa5a9f0f390b))
* **tui:** a capability declares how often its dashboard tile re-runs ([1d13e15](https://github.com/this-is-tobi/rta/commit/1d13e15e671730a77b82d29cf965004e398d66e6))


### Bug Fixes

* **audit:** an end-of-life date already behind us is said as such ([cca907a](https://github.com/this-is-tobi/rta/commit/cca907a37f78b021c5b861009ac6acfbb1d00c0e))
* **audit:** audit.kube.eol grades every row it reads, floating variants included ([b05a5cd](https://github.com/this-is-tobi/rta/commit/b05a5cd65c1de12bdfc813855cc8c59fb2d1f856))
* **cli:** a go-installed rta reports the module version, not dev ([01fb844](https://github.com/this-is-tobi/rta/commit/01fb8444074f9ffabaed5560a1707c59e857f61a))
* **cli:** a go-installed version compares equal to the archive's stamp ([6192cbb](https://github.com/this-is-tobi/rta/commit/6192cbbc6e689b24eb420e2b40e3ea33cfa32a26))
* **eol:** a cycle can be named by its codename ([7eaae64](https://github.com/this-is-tobi/rta/commit/7eaae644a3f311d6ddf8a5339e53ed06b0b88af3))
* **eol:** a watch entry in the old product/cycle spelling is refused, naming the new one ([20af09d](https://github.com/this-is-tobi/rta/commit/20af09d7157167132bd9edbe7bdd67418b4bbe7e))
* **eol:** eol check takes product@cycle, and a watch entry's product is trimmed ([03a4a97](https://github.com/this-is-tobi/rta/commit/03a4a9789353087aa25fa2944c59b87ca63e3a03))


### Code Refactoring

* **eol:** the endoflife.date client moves to a shared builtin package ([dc60325](https://github.com/this-is-tobi/rta/commit/dc60325ade339c5c7d0592ce85c0a734dbffdc1c))

## [0.23.0](https://github.com/this-is-tobi/rta/compare/v0.22.0...v0.23.0) (2026-09-20)


### Features

* **view:** a Table can say what it could not cover ([914c95c](https://github.com/this-is-tobi/rta/commit/914c95c41acb668864df849f6b3c297f5c8bc787))


### Bug Fixes

* **agent:** a dashboard that could not read something says so, rather than reporting nothing ([7f2e2f6](https://github.com/this-is-tobi/rta/commit/7f2e2f620c1b84fd6447d2aec833bfd587085c50))
* **agentlog:** the record that a segment was retired reads its own close ([5eb5658](https://github.com/this-is-tobi/rta/commit/5eb56589dddf0283d2ece0fd55a22b648e6258be))
* **audit:** a check that could not run is reported, instead of grading what it saw ([e89d973](https://github.com/this-is-tobi/rta/commit/e89d97353a9f4a15174c643c73e152c8f39fbaf8))
* **builtin:** six reads that could not read said nothing about it ([15d19f1](https://github.com/this-is-tobi/rta/commit/15d19f1ddbd8f832b921a266a6c33b2978195a62))
* **cli:** a count of one prints a singular noun, wherever the count is live ([870537c](https://github.com/this-is-tobi/rta/commit/870537c10ce680f1ef9f0e438b0de1be96c4b7e7))
* **cli:** a typo is answered in one sentence, and every extra argument is named ([3c60ddf](https://github.com/this-is-tobi/rta/commit/3c60ddf35faf385c3b1d5578737e765868c358bb))
* **doctor:** a profile problem is reported once, naming everywhere it applies ([1232430](https://github.com/this-is-tobi/rta/commit/1232430dfbdfb0e0f6d87dc4448a921c4395437e))
* **doctor:** say when a connected server is running another build ([cf670ae](https://github.com/this-is-tobi/rta/commit/cf670aebd326e92136904ee17d6534818aa33640))
* **git:** a repository whose packs this reader skips is refused, not guessed at ([90005e2](https://github.com/this-is-tobi/rta/commit/90005e20c684a6ab3925f9d96ded563bd684e7df))
* **grant:** allow says when an open server is on another build ([5cdd15a](https://github.com/this-is-tobi/rta/commit/5cdd15aa29ced585b55009fa1eb735203904adce))
* **grant:** an unknown role is answered the same way on every surface ([143ab77](https://github.com/this-is-tobi/rta/commit/143ab7796891c1df6a86aa20643480f7393dc1bb))
* **kv:** recipients says there is no store, instead of describing one that is not there ([df49407](https://github.com/this-is-tobi/rta/commit/df494078281594044bf60461148ecd725c7f75b3))
* **mcp:** the record says when a refusal was a connection that moved ([158c3e7](https://github.com/this-is-tobi/rta/commit/158c3e74193b5242df6dc9905f96c2dd1b0c7189))
* **paths:** a bare ~ resolves everywhere, not in three commands out of five ([f2a6e20](https://github.com/this-is-tobi/rta/commit/f2a6e20b035bb209dbad485327ba2ad3610e756c))
* **pkg,git:** five reads that could not compare said they had ([47ac7ad](https://github.com/this-is-tobi/rta/commit/47ac7ad7811a3498c2ef123959e1b617f2e1b7c0))


### Code Refactoring

* **format:** one vocabulary for counting, instead of nine copies and four meanings ([6e837c0](https://github.com/this-is-tobi/rta/commit/6e837c066b824f2662eba048a0c13e18ee21dd75))
* the thirteen hand-rolled slices.Contains become slices.Contains ([7e70571](https://github.com/this-is-tobi/rta/commit/7e70571940b336a40e8aaaa27993e0c775f9a288))

## [0.22.0](https://github.com/this-is-tobi/rta/compare/v0.21.1...v0.22.0) (2026-09-19)


### Features

* **audit:** grade a DKIM key's strength and its testing flag ([395a7e2](https://github.com/this-is-tobi/rta/commit/395a7e2bc33957e53f9e07f9c634b9595fe1eea4))
* **plugin:** a capability declares what the TUI may do with its result ([529dd9b](https://github.com/this-is-tobi/rta/commit/529dd9b9fc498805a862c321f92d65caf5d7c013))
* **plugin:** explain prints the declared actions, and sdktest checks Copy against the view ([72fe9e5](https://github.com/this-is-tobi/rta/commit/72fe9e5f6c0eae80b0563219bdb36577fc2f854e))
* **tui:** ? lists every key the screen answers ([aa6bac4](https://github.com/this-is-tobi/rta/commit/aa6bac4657a29d6a143073ce64c320c8b76c0aca))
* **tui:** row actions, toggles, copy and live refresh come from the declaration ([dba0c65](https://github.com/this-is-tobi/rta/commit/dba0c65f7242c0cb2498fc2c3fb6d51a76cf2b64))


### Bug Fixes

* **atomicfile:** a link that could not be made is not a lost race ([06f7dc8](https://github.com/this-is-tobi/rta/commit/06f7dc8f6013fa63ae732a47ff8901a22b20d93b))
* **atomicfile:** wait out a platform that will not let a file be replaced ([00ec023](https://github.com/this-is-tobi/rta/commit/00ec02305fb26e59cfefff078fea803f663d29b1))
* **audit:** a missing DMARC record names the parent policy it may inherit ([d287753](https://github.com/this-is-tobi/rta/commit/d287753dd69ba8cc7ea9ae06f812193a069dd383))
* **audit:** a TLS-RPT record with no rua= reports to nobody ([a3afc63](https://github.com/this-is-tobi/rta/commit/a3afc63bb220d4244a1eb53a0f0298e5b2af85b3))
* **audit:** an empty DMARC pct= is a syntax error, not the default ([c6bbf7d](https://github.com/this-is-tobi/rta/commit/c6bbf7d174d4b2e0cf9f9986f1b7499e7e2ee0d7))
* **audit:** an MTA-STS TXT record advertises a policy it does not prove ([2862604](https://github.com/this-is-tobi/rta/commit/28626049dfd8ee504cd0f404c12d1e12c61fdd22))
* **audit:** hold a mail domain to the same DNS label grammar as its selector ([71b042c](https://github.com/this-is-tobi/rta/commit/71b042cbdb335d8b43728ef92bcb7a26ddfe0aa7))
* **audit:** podsecurity grades init and ephemeral containers too ([66e83f1](https://github.com/this-is-tobi/rta/commit/66e83f168505b615cb53e411a3a4a5091b8ae680))
* **audit:** read one DKIM key per TXT record, and say when a selector holds two ([ef1fe03](https://github.com/this-is-tobi/rta/commit/ef1fe03c1e6ea35779865a1b43d3715e5c22b5c1))
* **cli:** name a credential's environment variable from the declaration ([975241e](https://github.com/this-is-tobi/rta/commit/975241ec0a11efee0321223cf4f154d7037bdeac))
* **docker:** the full image's Alpine base moves to 3.22.6, which patches openssl ([8311461](https://github.com/this-is-tobi/rta/commit/8311461bdd5a313d900bb73ce6bdb90eb116fcd1))
* **doctor:** name a seal key left with no lock file beside it ([8016153](https://github.com/this-is-tobi/rta/commit/80161531c619b8ffe9836839124964bef4fe21b9))
* **filelock:** a missed beat costs a beat, not the lease ([84c65b1](https://github.com/this-is-tobi/rta/commit/84c65b12fc466a3227603d7fff246690dc7c1f43))
* **filelock:** wait out a platform that will not let a lock go ([9d29127](https://github.com/this-is-tobi/rta/commit/9d291276c1f32b6d722c60af5cc2a85d39985f7d))
* **git:** blame and log take a file the way the boundary hands it, relative to the repository ([ddcbe88](https://github.com/this-is-tobi/rta/commit/ddcbe8866be69cd248d7b039d2750499f2436486))
* **kv:** notepad is the editor Windows guarantees ([536e783](https://github.com/this-is-tobi/rta/commit/536e7837bbbec5bd9cf6ca48699e66c28e92bdca))
* **lock:** a mutation that changes nothing writes nothing ([ec36b5d](https://github.com/this-is-tobi/rta/commit/ec36b5df832916670ff66a8c0c2cba51512a4c6a))
* **lock:** a remote add confirms what the operator typed, not the server's answer ([d021306](https://github.com/this-is-tobi/rta/commit/d021306dbefabecee9896290c2d1d89fd2c41da4))
* **lock:** a remote typo is refused before the passphrase ([b5b2f25](https://github.com/this-is-tobi/rta/commit/b5b2f250edb6c0118182d1b19e0db340b671fba0))
* **lock:** a truncated seal key names the file that fixes it ([0e0c9b9](https://github.com/this-is-tobi/rta/commit/0e0c9b9b43758deb8fc2132bd5b1600e54f36302))
* **lock:** the recovery hints paste on Windows, and an empty principal is refused early ([d44ce68](https://github.com/this-is-tobi/rta/commit/d44ce68fe6ee71c5c1019d947a86241681566d82))
* **net:** net.trace keeps the hops it collected when the run is stopped ([2b3ea3e](https://github.com/this-is-tobi/rta/commit/2b3ea3e85ab40eaa046bf46b059269c84a892090))
* **pkg:** pkg.upgrade keeps the manager's output off the screen the TUI draws on ([adcd53b](https://github.com/this-is-tobi/rta/commit/adcd53b03a600fb4b43fca788ab1d7b3c355df1d))
* **plugin:** an integer past what fits is refused, and every narrowing conversion is bounded ([e09e23f](https://github.com/this-is-tobi/rta/commit/e09e23f6dea234fc2f729915a907926f51e97ce6))
* **plugin:** state an input's help without naming the surface it arrives on ([a2875b4](https://github.com/this-is-tobi/rta/commit/a2875b4d52609534d3ede854136472a84684b0ba))
* **render:** break a long identifier after a separator, not mid-group ([5f23392](https://github.com/this-is-tobi/rta/commit/5f233926e259d51e4f7855cffdd905abac38746a))
* **seal:** an unreadable seal key is a read failure, not a missing key ([7bb7875](https://github.com/this-is-tobi/rta/commit/7bb7875981b0552fa04c7b369b12cab74b051acd))
* **tui:** a row taller than the screen is drawn at the height that fits ([ce0c002](https://github.com/this-is-tobi/rta/commit/ce0c00260983547d2bdfe750b86204d8436d4194))
* **tui:** keep a ceiling on a run that opened a port-forward ([05b6dd0](https://github.com/this-is-tobi/rta/commit/05b6dd0f820330187631e83fac5cc95e01b90934))
* **tui:** name the dashboard's own deadline when a tile stops answering ([a2c07a1](https://github.com/this-is-tobi/rta/commit/a2c07a195e376cb9c596555422292e691db5288d))
* **tui:** paint nothing until the terminal size is known ([a140a66](https://github.com/this-is-tobi/rta/commit/a140a66ff7e05a0086f98d44dc4b4899eb06c9eb))
* **tui:** path completion splits on either separator on Windows ([85d3b7a](https://github.com/this-is-tobi/rta/commit/85d3b7a44f126899547c8c23b6442e6df6d9fbb4))
* **tui:** quit cancels the run from every screen, and the deadline paths are pinned ([b86ebb4](https://github.com/this-is-tobi/rta/commit/b86ebb457f36e0869ae0d817b311b8c8fc7df066))
* **tui:** re-window the dashboard when a tile's answer changes its row height ([c82a966](https://github.com/this-is-tobi/rta/commit/c82a96613e61c462e4a355fe88fcb75f203e6007))
* **tui:** stop cutting an asked-for capability run off at thirty seconds ([4337a19](https://github.com/this-is-tobi/rta/commit/4337a19dc9e710db94263dfcc9995d26282c89ea))
* **tui:** stop promising that esc leaves a run running ([93fd98b](https://github.com/this-is-tobi/rta/commit/93fd98bbb383148bbdbe459c2f437107734c15bd))


### Code Refactoring

* **audit:** decide a mail domain exists from the lookups already made ([1a4a95e](https://github.com/this-is-tobi/rta/commit/1a4a95e3ec0a5bb4ad185aa47b8270f59b73d927))


### Dependencies

* **goreleaser:** the release does ship an SBOM, and the footer says when it applies ([5ca78c2](https://github.com/this-is-tobi/rta/commit/5ca78c250dac1421f0abcdad233124e3253f3cf9))
* **make:** chart-docs runs a helm-docs built from source at a pinned version ([92cb637](https://github.com/this-is-tobi/rta/commit/92cb637ac5b4b2444409afe0b1ac6c3ee7499826))
* **make:** guard bump-index's ref, and pin chart-docs to the helm-docs digest ([557ac27](https://github.com/this-is-tobi/rta/commit/557ac27ab4e08536479fe6fa69828b23b93ee473))

## [0.21.1](https://github.com/this-is-tobi/rta/compare/v0.21.0...v0.21.1) (2026-09-16)


### Bug Fixes

* **audit:** audit.mail queries the domain its argument reads as ([584bf12](https://github.com/this-is-tobi/rta/commit/584bf126bc0dffbc832801fd56d68f38cc976ed1))
* **audit:** audit.mail stops reporting three false all-clears ([62afdee](https://github.com/this-is-tobi/rta/commit/62afdee41806d138707ecf7b57b46af9fc336c36))
* **deps:** bump grpc-go past the HIGH severity CVE-2026-84445 ([413c690](https://github.com/this-is-tobi/rta/commit/413c6903c5ebda30f279283a61d7609d57ce1955))
* **tui:** a row action keeps the aim of the listing it was pressed in ([bbc8912](https://github.com/this-is-tobi/rta/commit/bbc89129157d1419afaa2f9acc8eb2eb89d0b297))
* **tui:** the dashboard stops advertising a tile action its own keys shadow ([420cdf6](https://github.com/this-is-tobi/rta/commit/420cdf625aef1b3a7bfd29a37eb7bde9fd1a1f24))

## [0.21.0](https://github.com/this-is-tobi/rta/compare/v0.20.0...v0.21.0) (2026-09-15)


### Features

* **plugin:** refuse an upgrade that widens what a plugin may do ([093189b](https://github.com/this-is-tobi/rta/commit/093189b0d734a7e0d6abc216db1f2f709bfcd925))
* **plugin:** sweep every plugin with --all on upgrade, untrust and remove ([7d08b67](https://github.com/this-is-tobi/rta/commit/7d08b6713f19567658f55c245d46a2705fd3cf2f))


### Dependencies

* **docker:** the full image builds from the index's newest commit ([6c648a1](https://github.com/this-is-tobi/rta/commit/6c648a160a5601e233cfce4f7a850f623aac8003))

## [0.20.0](https://github.com/this-is-tobi/rta/compare/v0.19.0...v0.20.0) (2026-09-14)


### Features

* **chart:** the full image needs nothing copied into the data volume ([27f78c5](https://github.com/this-is-tobi/rta/commit/27f78c53a875fb3d2ade1021871397a4410a100c))
* **docker:** the full image installs its plugins from the official index ([2905e53](https://github.com/this-is-tobi/rta/commit/2905e53a17ed47b71c9ec86c8cebee970023fc70))
* **plugin:** a read-only system root for what an image or a package installed ([b753415](https://github.com/this-is-tobi/rta/commit/b753415958c4759678b0230a0506e7bfb1fe6d07))
* **plugin:** an index attaches pinned at a ref ([ef72f9d](https://github.com/this-is-tobi/rta/commit/ef72f9ddad86126446ae2046d5a43c7776adf4a3))

## [0.19.0](https://github.com/this-is-tobi/rta/compare/v0.18.0...v0.19.0) (2026-09-14)


### Features

* **cli:** group the root help by what a command is for ([e33392c](https://github.com/this-is-tobi/rta/commit/e33392ca164bbee0895d8181dd34231e56cd81a8))
* **tui:** a destructive run is confirmed on what it would do ([8c8b724](https://github.com/this-is-tobi/rta/commit/8c8b7245bed2205a14d143a0e095e9a3047cbb1b))


### Bug Fixes

* **cli:** find a view error through wrapping ([05aaa3e](https://github.com/this-is-tobi/rta/commit/05aaa3e694401d974e3c4c7958ebf025a77ad9f5))
* **cli:** suggest the nearest verb below the root too ([e3b5b88](https://github.com/this-is-tobi/rta/commit/e3b5b8855e62e184da38d7d0d5b51d488423e7af))
* **mcp:** state the request body limit, and bind listeners under the command's context ([f93e852](https://github.com/this-is-tobi/rta/commit/f93e85220853cbbbc677dfb6637bf8f4e9f98808))
* **mcp:** the path gate covers rta's configuration as it covers its state ([547923b](https://github.com/this-is-tobi/rta/commit/547923bad7d787fcd528b8bfd94b2f873dac437c))
* **paths:** create the data directory owner-only, from one place ([ed661b9](https://github.com/this-is-tobi/rta/commit/ed661b99a17bd69d8b8f75d42b50da467ae8f5cc))
* **plugin:** scaffold against the released SDK, not a checkout ([af8eeb2](https://github.com/this-is-tobi/rta/commit/af8eeb230ea4200511a450f8fdede6a59ea2a802))
* **sys:** read cpu usage from the per-core counters, never a frozen total ([2363200](https://github.com/this-is-tobi/rta/commit/2363200514e3f6d60297b22aaba9d3b2dd040e54))
* **tui:** a launched search does not follow you back ([5f33b9c](https://github.com/this-is-tobi/rta/commit/5f33b9c983dcffe2ecc0cc175891844759c40345))
* **tui:** one help bar per form, and it says why a field refused ([03475dc](https://github.com/this-is-tobi/rta/commit/03475dc80bf492aa22cfb0f07eee25f1d41c37c4))
* **tui:** the catalogue keeps its permission column at eighty columns ([d7e7233](https://github.com/this-is-tobi/rta/commit/d7e723378c990fff0afe49218e7c2599f63f5504))


### Code Refactoring

* **doctor:** one function per group of rows ([dbcabe9](https://github.com/this-is-tobi/rta/commit/dbcabe987fe73fd6fec9f4200b88d86859911533))
* **operator:** a remote call carries the command's context ([7e87900](https://github.com/this-is-tobi/rta/commit/7e87900bff2a4ca0196fc2720dcedf7c5e8a8670))
* remove code nothing calls, and comments about milestones that shipped ([cffc6bc](https://github.com/this-is-tobi/rta/commit/cffc6bc0bcd0fa3cd113767c881abc120898bb2f))


### Dependencies

* a size ceiling the build refuses to exceed ([b61c69a](https://github.com/this-is-tobi/rta/commit/b61c69a58072e046da11010db0cd6e592414ece9))

## [0.18.0](https://github.com/this-is-tobi/rta/compare/v0.17.0...v0.18.0) (2026-09-13)


### Features

* **findings:** a citation links to where its text is read ([4e18a51](https://github.com/this-is-tobi/rta/commit/4e18a518c654223b9ad46c717c1bcadcaaeb182c))
* **tui:** the store asks for its passphrase once per sitting ([b04a2b6](https://github.com/this-is-tobi/rta/commit/b04a2b68aec8f16354f80be0482609366e844982))


### Code Refactoring

* **audit:** lift the findings report into pkg/findings ([6d599d5](https://github.com/this-is-tobi/rta/commit/6d599d52e4cda5b8cf04516f2eea60da60bacd38))

## [0.17.0](https://github.com/this-is-tobi/rta/compare/v0.16.0...v0.17.0) (2026-09-11)


### Features

* **cd:** publish and attest the chart on every release ([06c9e42](https://github.com/this-is-tobi/rta/commit/06c9e4202f3f1c65cd7a3fea543c49368aa1851b))
* **chart:** a Helm chart for rta MCP servers, one instance per person ([e59ccb7](https://github.com/this-is-tobi/rta/commit/e59ccb7cd50427da178d3c9c49030286ef331b87))

## [0.16.0](https://github.com/this-is-tobi/rta/compare/v0.15.0...v0.16.0) (2026-09-09)


### Features

* **audit:** grade a containerised rta against the documented recipe ([ad91296](https://github.com/this-is-tobi/rta/commit/ad91296adf89bc0f474c13c2c987cf99b102e765))
* **mcp:** probes and counters on a second listener, with --observe ([3d629c9](https://github.com/this-is-tobi/rta/commit/3d629c915fae24dca3e77e1c69042f07c73320f4))


### Bug Fixes

* **app:** --help documents the arguments a command takes ([c2e01d8](https://github.com/this-is-tobi/rta/commit/c2e01d82e078a771a928aa52114c83bcd5f5f90c))
* **audit:** grade a remote MCP server's credential like a local one ([d47984d](https://github.com/this-is-tobi/rta/commit/d47984df421b060173039b770cfd01239b17c7fe))
* **audit:** the same config file is never audited twice ([46bd529](https://github.com/this-is-tobi/rta/commit/46bd529b3881c4d659ccf47562ee3e0ed97f91a5))

## [0.15.0](https://github.com/this-is-tobi/rta/compare/v0.14.0...v0.15.0) (2026-09-08)


### Features

* **app:** add --global to `rta mcp install` ([6f2ce9a](https://github.com/this-is-tobi/rta/commit/6f2ce9af533471c0b262b9d8cb7957172cdd5df3))
* **app:** add `rta profile repin` to re-key stale plugin pins in bulk ([5ffc3f5](https://github.com/this-is-tobi/rta/commit/5ffc3f5e06a7d6f924593f9613b3ed94739a5139))
* **eol:** suggest a product's names and its own release cycles ([095fc27](https://github.com/this-is-tobi/rta/commit/095fc27c49df17c2b933b24a5ecbbec4489522be))
* **lock:** suggest currently-frozen names on lock.rm ([b526860](https://github.com/this-is-tobi/rta/commit/b526860fb5c99522af577fb4d00c58d888aa36c0))


### Bug Fixes

* **app:** --global refuses only where a command would actually run ([e3f9f54](https://github.com/this-is-tobi/rta/commit/e3f9f544c0b12b47effd5b4d12ea6b8f48793e02))
* **app:** mcp install honours --dry-run ([8872026](https://github.com/this-is-tobi/rta/commit/8872026d6e79e37a82741fd229ea2c00ef908f82))
* **app:** plugin install/remove/upgrade/index honour --dry-run ([687f9fe](https://github.com/this-is-tobi/rta/commit/687f9fe1bbd0bfbebf42b727d737b7ec4a1ac393))
* **app:** plugin trust/untrust/allow/disallow/new honour --dry-run ([86690e3](https://github.com/this-is-tobi/rta/commit/86690e35e763eb37525ac5fd2c58d2aabd66f9da))
* **app:** profile set/rm and policy init/require honour --dry-run ([b567bd6](https://github.com/this-is-tobi/rta/commit/b567bd68f7fab9b77f79f7306c1caea66c5f51ba))
* **app:** refuse a profile repin that would fold two entries into one ([e962b1b](https://github.com/this-is-tobi/rta/commit/e962b1b0eeda2e42fc3d9e8e12b5d95ef252c04a))
* **app:** rta use honours --dry-run ([238dc65](https://github.com/this-is-tobi/rta/commit/238dc65ae3c300dcce96a9cf0e969598710219ba))
* **atomicfile:** cap Publish's fallback read, the same as ReadCapped ([1cb2efb](https://github.com/this-is-tobi/rta/commit/1cb2efb532fea4e331cbbd72119ad6864994b9e4))
* **audit:** gate audit.mail the way audit.web already is ([ad7e429](https://github.com/this-is-tobi/rta/commit/ad7e42926d32afb384896992fdb37039d0f15221))
* **filelock:** a stale lock rta cannot remove refuses instead of spinning ([e0c8ac5](https://github.com/this-is-tobi/rta/commit/e0c8ac5e6f5c3f6d5d2bb224b6641eff99378aea))
* **git:** mask a bare-userinfo PAT in a remote URL ([35a7f19](https://github.com/this-is-tobi/rta/commit/35a7f19080dba1b8cae356bba3e884025ff89cdc))
* **grant,plugin:** close the dead-grant scope class at both ends ([c554ae0](https://github.com/this-is-tobi/rta/commit/c554ae0b6371060d6e7cf333c80d1c0c4feebd3c))
* **http:** check the real destination before a proxy can hide it ([8a3f097](https://github.com/this-is-tobi/rta/commit/8a3f09706cd1b09833b86232d6039640ac630687))
* **keys:** cap Publish's fallback read on restored keys, not len(this write) ([525467b](https://github.com/this-is-tobi/rta/commit/525467b046a109002c237886ee171c23157c3b86))
* **net:** gate dns, trace and ping the way probe already is ([594eb3e](https://github.com/this-is-tobi/rta/commit/594eb3e3d136f4758814af4813565027ea917997))
* **plugindist:** resolve reads a manifest through the same guard search uses ([8284257](https://github.com/this-is-tobi/rta/commit/8284257568facd05bd6881ad0ac25aa9bd9190a9))
* **policy:** forbid a namespace grant that contains a forbidden capability ([0d462f5](https://github.com/this-is-tobi/rta/commit/0d462f5be7303655d9325545d3d20a22cbe0fb4a))
* **tui:** a broken profile binding refuses instead of running unprofiled ([1c871f1](https://github.com/this-is-tobi/rta/commit/1c871f1ab761e1bb3169128806a0e1c01247286c))
* **tui:** a run refused by profile resolution renders its refusal ([7101a48](https://github.com/this-is-tobi/rta/commit/7101a48ce31aa37cf35c67eb70783f8bc3c27ec1))
* **tui:** flashText defaults to the generic fallback, not the raw value ([2657af0](https://github.com/this-is-tobi/rta/commit/2657af0190d3bef332e187856c3e4ef574a129a8))
* **tui:** kv.get's reveal lands on its own page, not the flash line ([8509a9e](https://github.com/this-is-tobi/rta/commit/8509a9e3d5759d958254aecd696bb4213c69d856))
* **view:** truncate an over-long table row in Redact, not per-renderer ([d12bcd5](https://github.com/this-is-tobi/rta/commit/d12bcd5960a2ff493bcaf11b35a5ad471de70cc0))


### Dependencies

* **docker:** add make bump-plugins to rewrite the full image's pins ([841e6a2](https://github.com/this-is-tobi/rta/commit/841e6a21c40eed9feabdee1a6267499a91695ec9))

## [0.14.0](https://github.com/this-is-tobi/rta/compare/v0.13.0...v0.14.0) (2026-09-06)


### Features

* **audit:** the environment check is a capability, so doctor is on every surface ([8b19594](https://github.com/this-is-tobi/rta/commit/8b195941829e3f91076f6a715d8663a2676a9acb))
* **kv:** the listing says how many earlier values each entry keeps ([163af18](https://github.com/this-is-tobi/rta/commit/163af18fce72d686376c52e86ce2d88ab3f4b5b5))


### Bug Fixes

* **doctor:** the confinement row names the one readable place inside rta state ([47a4789](https://github.com/this-is-tobi/rta/commit/47a478920f5c728ff4f6e8a910cd900100837fff))
* **pluginhost:** an installed plugin can read its own directory, so it can verify a certificate ([043051c](https://github.com/this-is-tobi/rta/commit/043051c8c2b114748d986eda5359414f744fb173))
* **profile:** a picked instance seeds the form it was picked on ([ad2a430](https://github.com/this-is-tobi/rta/commit/ad2a4303dcfb2bfe63899046c463e88d6e0c7ecb))

## [0.13.0](https://github.com/this-is-tobi/rta/compare/v0.12.0...v0.13.0) (2026-09-06)


### Features

* **agent:** the log filters by role, the overview names the roles standing, and allow takes --role ([16a240d](https://github.com/this-is-tobi/rta/commit/16a240d301ab97dd8d5174ea630f178a269bda01))
* **audit:** the harness deny list is derived from the catalogue ([59c6060](https://github.com/this-is-tobi/rta/commit/59c60606234de562edb888ad7b6e92751e0d962d))
* **config:** a role is a named list of grant lines, in your config or the team's policy file ([42fb56e](https://github.com/this-is-tobi/rta/commit/42fb56e836ef54b006f7340c913acdbc584f3a79))
* **grant:** a grant remembers its role, and Issue says what it replaced ([411d7b3](https://github.com/this-is-tobi/rta/commit/411d7b3571557a065d4348e1f4e3956ce260babc))
* **grant:** a role is issued whole under one passphrase — grant issue, grant roles, --role ([ae9e6dd](https://github.com/this-is-tobi/rta/commit/ae9e6dde34f17a15fb6f6ffbdddff0e315ff4af5))
* **grant:** roles in force on the roster, and an own role may name its agent ([b3ba407](https://github.com/this-is-tobi/rta/commit/b3ba407b2ebdcf7afc0b7b00dbdbfc42712e850a))
* **record:** a row names the role the covering grant was issued under ([cf8f4c7](https://github.com/this-is-tobi/rta/commit/cf8f4c7da7cfdc5bdb03a86957b377fb25f709e1))


### Bug Fixes

* **policy:** a key the file does not have refuses the file ([5ad448c](https://github.com/this-is-tobi/rta/commit/5ad448cdb3f188555930351ce835ab931183326e))

## [0.12.0](https://github.com/this-is-tobi/rta/compare/v0.11.0...v0.12.0) (2026-09-06)


### Features

* **agent:** presence says whether a server asks, and where its paths are confined ([c92ba63](https://github.com/this-is-tobi/rta/commit/c92ba6376504f694ac4a2c0a9ff40fb832484609))
* **consent:** a retry of a parked call joins the same question ([92bc4bf](https://github.com/this-is-tobi/rta/commit/92bc4bff67dcaa1fd8e74fcaa320df10b3ba637e))
* **doctor:** standing locks are a row ([32cf950](https://github.com/this-is-tobi/rta/commit/32cf950c534cb67ad1951d879013fa4df971d1ae))
* **doctor:** the data directory's mode is a row ([9716083](https://github.com/this-is-tobi/rta/commit/97160836e05743f8dd6f1a74dac7a733d8d0b114))
* **mcp:** a caller that keeps being refused is answered slower, and so is a rejected bearer ([bbd1970](https://github.com/this-is-tobi/rta/commit/bbd1970c302a4730f9e6c80c204aaaef8c763caa))
* **plugin:** an input can say it points at another machine, or is only read beside one ([972d09b](https://github.com/this-is-tobi/rta/commit/972d09b904140e135e04d55fac226cc3a1787f56))
* **tui:** the lock key fills the agent in, the queue refreshes, and a row's form stays local ([b332fd6](https://github.com/this-is-tobi/rta/commit/b332fd66fe6e1e063ad466ec4ff41ea61b40c165))


### Bug Fixes

* **agent:** the detailed overview's empty sections are sentences ([0e8538c](https://github.com/this-is-tobi/rta/commit/0e8538cfe8dfa4a941b18e28fad635ac953d698a))
* **agent:** the record's section is addressed as record ([1f0507b](https://github.com/this-is-tobi/rta/commit/1f0507bb655c3c9a654a9e0a0b5e78df57817318))
* **app:** a missing argument is named, with the line to type ([994a59f](https://github.com/this-is-tobi/rta/commit/994a59f53206e9aa6143758e9e1476dd3ba18be9))
* **app:** long helps flow to the terminal's width ([deb2e62](https://github.com/this-is-tobi/rta/commit/deb2e62d8a5b3a33f7e0f9f520b6d56968dfa3fa))
* **explain:** a human-only card no longer prices a grant it would refuse ([18e0a0c](https://github.com/this-is-tobi/rta/commit/18e0a0ced0c01da42be0e0ebdf53c5b8e2e6a68d))
* **grant:** completion, the guard line and the allow sentence say only what is true ([dac1c52](https://github.com/this-is-tobi/rta/commit/dac1c523a713ca9744f8c9aba64ed846d2600a1a))
* **http:** a summary the help renderer keeps as written ([6bc7ab0](https://github.com/this-is-tobi/rta/commit/6bc7ab04747795add4810861a5eadcfcdb29e826))

## [0.11.0](https://github.com/this-is-tobi/rta/compare/v0.10.0...v0.11.0) (2026-09-06)


### Features

* **agent:** a connected client is visible before it makes a call ([16a6b34](https://github.com/this-is-tobi/rta/commit/16a6b3455e920e7b3e4ae88d7b99ca0a58c774d3))
* **agent:** the log ends on the latest call, and a table can say its newest row is last ([a084c67](https://github.com/this-is-tobi/rta/commit/a084c675d5be58c60fc518ef2eb572513af7a4ff))
* **grant:** a grant is the only allow, and it binds to the artifact ([5379c61](https://github.com/this-is-tobi/rta/commit/5379c61cd3a6efee5db19f5092455d4eb95b7cea))
* **mcp:** every agent has a name, and a grant knows whose it is ([3bdab34](https://github.com/this-is-tobi/rta/commit/3bdab34e5e5adeab79744f95e5ad6af0b1be16ef))
* **pkg:** which managers the machine has is a table that answers in a moment ([5029ea8](https://github.com/this-is-tobi/rta/commit/5029ea8265ef2026e4bc9117cb712868bf7063b5))
* **plugin:** a capability can say it is for the person at the terminal ([bf0eff4](https://github.com/this-is-tobi/rta/commit/bf0eff4ffb9ee404690771b93f59eb5e6ba71170))
* **tui:** the arrows browse a box's offer before anything is typed ([fde9e1a](https://github.com/this-is-tobi/rta/commit/fde9e1afdfba80f4e6beb43e843aff6fc6cd732c))


### Bug Fixes

* **agent:** a live answer with --ttl names the record it granted ([38172be](https://github.com/this-is-tobi/rta/commit/38172be11ee2abc07b85b3fd0c108ea80543da40))
* **agentlog:** a lost end mark is admitted in the chain, and a key is never minted over a record ([66a8930](https://github.com/this-is-tobi/rta/commit/66a89307d571b8afd24789fd51cf31be7177f522))
* **agentlog:** one oversized row can no longer end the record ([6a86217](https://github.com/this-is-tobi/rta/commit/6a86217c27ad3a90fe94f8a50a860730a55ed8e8))
* **agent:** the queue and the overview say what stands, and an answer says when it releases nothing ([d10d23a](https://github.com/this-is-tobi/rta/commit/d10d23a70758c3357330b2e848455327d28bbd6c))
* **agent:** the record ships from its cursor forward, counts by time, and names unknown tools ([3be9c68](https://github.com/this-is-tobi/rta/commit/3be9c68bf42cd6de55540ddbd89b693c4af18adf))
* **app:** a noun's help names its verbs, and no help line opens with a word the renderer mangles ([278d5ab](https://github.com/this-is-tobi/rta/commit/278d5abc4f0c4071409fb3dc19c42b4374fbd11b))
* **grant:** a grant nothing could spend is refused, and the rest is said in a person's words ([42a9abb](https://github.com/this-is-tobi/rta/commit/42a9abbd541cd2816bade2643e65560bbd95433f))
* **grant:** one write for the guard, one screen for its state, renew like revoke, rows seed ([0571fcf](https://github.com/this-is-tobi/rta/commit/0571fcf093c72fd83dbc69e00530924d648f070c))
* **lockdown:** a locked agent is not handed its own unlock command ([5977101](https://github.com/this-is-tobi/rta/commit/5977101837b6e0cbcdedfdd41106689d89520cc4))
* **lock:** who placed a lock is measured, not assumed ([b075221](https://github.com/this-is-tobi/rta/commit/b075221b54e875b2b75f2e86225635fcab515d34))
* **mcp:** a failed call spends its use, a declined call says so, and the hint names the agent ([6b6cb0b](https://github.com/this-is-tobi/rta/commit/6b6cb0b50d1e5b150ae072b3ff9319c5bbd50786))
* **mcp:** a machine that requires a repository policy refuses to serve without one ([4d7f04e](https://github.com/this-is-tobi/rta/commit/4d7f04e76aaf7c16cae941819dbcac640edd6ba8))
* **mcp:** a short token is refused, an exposed bind is announced, and startup says what it means ([158aa48](https://github.com/this-is-tobi/rta/commit/158aa48c6ccac1b93ea857a7e8ca4d7d39991fd6))
* the data directory is created for its owner alone ([aada406](https://github.com/this-is-tobi/rta/commit/aada406ee049d4fdadf092a6c88ee91898ccdaad))


### Code Refactoring

* **agentlog:** the record says which files are its own ([0fd5d8c](https://github.com/this-is-tobi/rta/commit/0fd5d8ceb67946782bf506b29c0e245d11d9d00a))
* **session:** an open server says so, instead of being guessed at ([460f1cb](https://github.com/this-is-tobi/rta/commit/460f1cb8df5bba51a37ae42938cea47f20765198))
* trim the surfaces the deep check found saying too much ([58a6947](https://github.com/this-is-tobi/rta/commit/58a69475706d4382ffd3feb869693e833db4d634))

## [0.10.0](https://github.com/this-is-tobi/rta/compare/v0.9.0...v0.10.0) (2026-09-05)


### Features

* **http:** a status code explains itself, offline ([df1ca22](https://github.com/this-is-tobi/rta/commit/df1ca22dde9f74f4828656355ed14ded0841a894))
* **pkg:** what is outdated on this machine, and one upgrade at a time ([072df88](https://github.com/this-is-tobi/rta/commit/072df8861ef76ec96706fbd0ca8a07b6f9bceec0))
* **profile:** the badge colour is offered where a profile is edited ([84202d7](https://github.com/this-is-tobi/rta/commit/84202d792bbd07c48a1f79a0fda4f5e72fe14670))
* **tui:** the forward's coordinate is in the boxes, and typing over it goes around the forward ([474ee80](https://github.com/this-is-tobi/rta/commit/474ee80b5318e01eec988947d47e9ba18fe91a0a))
* **tui:** the instant no is one key away from the screen that makes you want it ([b76b012](https://github.com/this-is-tobi/rta/commit/b76b012d6bb29cd7b29f1040786b1b2e3ea7e7de))

## [0.9.0](https://github.com/this-is-tobi/rta/compare/v0.8.0...v0.9.0) (2026-09-05)


### Features

* **git:** a branch says what it tracks and whether that still exists ([c9a1ca3](https://github.com/this-is-tobi/rta/commit/c9a1ca3334bed7ed13e25b812e783c552e481a5e))
* **plugin:** a plugin's reference page is written from its declaration ([51125d5](https://github.com/this-is-tobi/rta/commit/51125d5c584a72d5187b8dae63ea0ea4dfdb3e39))


### Code Refactoring

* **note:** a to-do is a note with a checkbox, and one key flips it ([b97fe77](https://github.com/this-is-tobi/rta/commit/b97fe772ca1323ab2565ec5218abd4010e0d5840))

## [0.8.0](https://github.com/this-is-tobi/rta/compare/v0.7.0...v0.8.0) (2026-09-05)


### Features

* **audit:** the namespace an audit narrows to is a flag a profile can carry ([a21f32f](https://github.com/this-is-tobi/rta/commit/a21f32fd33458984b0b2602f37fec1d1c029f7b5))
* every preference an operator would set once is a config key ([0ac3ff6](https://github.com/this-is-tobi/rta/commit/0ac3ff6fa15ac1466075a0deced21f1d55314495))
* **kv:** a mistake is undone by name, and the store has a shape ([36a139d](https://github.com/this-is-tobi/rta/commit/36a139dd4d39757fbbeab0f0394c5bd34972e9cc))


### Code Refactoring

* the repository is rta, the name the binary has always had ([cf9a973](https://github.com/this-is-tobi/rta/commit/cf9a9731ccd4130a0c91cc37b70a1e7b2598e0db))

## [0.7.0](https://github.com/this-is-tobi/rule-them-all/compare/v0.6.0...v0.7.0) (2026-09-04)


### Features

* **eol:** a watchlist graded in one call, and a search over the catalogue ([ac87fbc](https://github.com/this-is-tobi/rule-them-all/commit/ac87fbcd3a8cbacbd8143177cf5a621bdfa526dd))
* **eol:** end-of-life checks are built in ([4a58644](https://github.com/this-is-tobi/rule-them-all/commit/4a586449d58712d75d9a981eab31e5c15995b7f6))
* **plugins:** an index keeps its manifests under index/, not plugins/ ([27619b4](https://github.com/this-is-tobi/rule-them-all/commit/27619b406820fd60994091c9fc63b383d5d2de2b))
* **plugins:** the first-party index is known by name ([f5ec863](https://github.com/this-is-tobi/rule-them-all/commit/f5ec863774ee172e0332f8081d5a8bd54814aaea))


### Code Refactoring

* **plugins:** the eleven first-party plugins move to rta-plugins ([fbd2950](https://github.com/this-is-tobi/rule-them-all/commit/fbd2950d997e6936c1474348a20734fbe42b07ea))


### Dependencies

* **docker:** the full image installs each plugin's own release ([498b176](https://github.com/this-is-tobi/rule-them-all/commit/498b176ceceb6707753cd7fb5442cdc486820283))

## [0.6.0](https://github.com/this-is-tobi/rule-them-all/compare/v0.5.0...v0.6.0) (2026-09-04)


### Features

* **plugins:** a plugin's version is stamped by the build, not typed into it ([01479b1](https://github.com/this-is-tobi/rule-them-all/commit/01479b1bcac1b51730d68cf74454a567d1065247))
* **plugins:** install a plugin from an OCI registry ([de0b30f](https://github.com/this-is-tobi/rule-them-all/commit/de0b30f0de848e3e3fb1fe8f1e628761244f40ae))


### Bug Fixes

* **plugins:** a file:// artifact could not be installed on Windows ([7a5c666](https://github.com/this-is-tobi/rule-them-all/commit/7a5c666c3a4a7cedbcfbf33290364c5565d53007))
* **plugins:** an install could fail on Windows because it had just run the artifact ([2aa6bfd](https://github.com/this-is-tobi/rule-them-all/commit/2aa6bfd300a29393fcbde79ca77005f5af69fa4b))
* **plugins:** no plugin could launch on Windows, whatever else was fixed ([90fcbd6](https://github.com/this-is-tobi/rule-them-all/commit/90fcbd6b433fa95d354d4fbd16e657001391a225))
* **plugins:** rta could not load a plugin on Windows at all ([779c126](https://github.com/this-is-tobi/rule-them-all/commit/779c126a2c21b2c1c92c099bb6f7ea7c3e8fd9d3))
* **tui:** fixing a stale pin dropped every key the form did not show ([8a48e2a](https://github.com/this-is-tobi/rule-them-all/commit/8a48e2ac900983a46b39365b31afb7ddab92b5ea))
* **tui:** re-pinning or labelling a connection erased what it configured ([b9e7ad7](https://github.com/this-is-tobi/rule-them-all/commit/b9e7ad73e1b18a4399522f594276409597e4a5b0))

## [0.5.0](https://github.com/this-is-tobi/rule-them-all/compare/v0.4.0...v0.5.0) (2026-09-04)


### Features

* **cnpg:** read the Backup objects, and ask for one using the cluster's own configuration ([2698c90](https://github.com/this-is-tobi/rule-them-all/commit/2698c902c943554060906579776f69bb0d998ce4))
* **cnpg:** recovery settings on the status page, and the volumes a cluster actually got ([8a8c0ad](https://github.com/this-is-tobi/rule-them-all/commit/8a8c0ad96df34e510d7717c9ec931e12e3e31928))
* **etcd:** back up the whole keyspace, and say why nothing restores it ([bb8508f](https://github.com/this-is-tobi/rule-them-all/commit/bb8508f7053487a61299359cb16f13d99bcdd910))
* **net:** net.listen — what this machine has open, and which process holds it ([ce82155](https://github.com/this-is-tobi/rule-them-all/commit/ce82155f804e7e6990fe5045661f14974c06c55c))
* **pg,mysql,mariadb,qdrant,vault:** say on the receipt what each backup leaves behind ([2ddd72e](https://github.com/this-is-tobi/rule-them-all/commit/2ddd72ece2fb9c6dfb51bf3568e933ef63af37e6))
* **profile,cli,tui:** mark an environment with a colour, and say which one you are in ([12a8f30](https://github.com/this-is-tobi/rule-them-all/commit/12a8f30d30df77b7fb4ba7855d99e24803a8527e))
* **time,codec,agent:** read an instant, and date the claims a JWT states as numbers ([c3b0165](https://github.com/this-is-tobi/rule-them-all/commit/c3b0165a12ab8460f92adafd9482557595abb349))
* **tui:** band the plugin inventory by where its bytes came from ([32ac5ee](https://github.com/this-is-tobi/rule-them-all/commit/32ac5ee964f3203a9636bd52e0d943074297e05f))
* **tui:** say which stored entry an environment fills a box from ([a6f5b9f](https://github.com/this-is-tobi/rule-them-all/commit/a6f5b9f9604feb4e50c2e00fa0ba694061986d5f))
* **view,cli,kube,sys:** grade a usage percentage green, amber or red ([f69c3c4](https://github.com/this-is-tobi/rule-them-all/commit/f69c3c467f5619de094419adac7f085371a4903b))


### Bug Fixes

* **cnpg:** the backup pre-flight was blind to the arrangement it was written for ([c6967f5](https://github.com/this-is-tobi/rule-them-all/commit/c6967f5aba41dd78563d01e53b22cd73b00b18f1))
* **plugin:** a repository that is not an index is refused, not attached empty ([5ab0259](https://github.com/this-is-tobi/rule-them-all/commit/5ab025948a749893a81c486f9a245faa258b3ffb))
* **plugin:** an index is somebody else's repository, and Manifests read it like it was not ([279c30b](https://github.com/this-is-tobi/rule-them-all/commit/279c30b8d3599410ac7f6e5d3c46a87d81536870))
* **plugin:** search named one unreadable index and stopped ([93f608a](https://github.com/this-is-tobi/rule-them-all/commit/93f608a952777fabf28951a61ec1a9d322548f96))
* **profile:** two profile names could derive the same credential variable ([e0c776e](https://github.com/this-is-tobi/rule-them-all/commit/e0c776e2e2fd1381d81e0e74b2e826fdda0c3d34))
* **theme:** a usage cell rta could not read was painted green ([68034ce](https://github.com/this-is-tobi/rule-them-all/commit/68034ce7c6361b465a2184de4b2ebde76ed99b15))
* **tui:** the plugin inventory said "1 capabilities" ([634253b](https://github.com/this-is-tobi/rule-them-all/commit/634253bed2434b5d2ca7d9c2a53ec215b5ad9a75))

## [0.4.0](https://github.com/this-is-tobi/rule-them-all/compare/v0.3.0...v0.4.0) (2026-09-03)


### Features

* **agentlog:** split the code from the sentence - stable event codes on every row ([da55cb2](https://github.com/this-is-tobi/rule-them-all/commit/da55cb2b86cf0d8e7fe7fa0806e47f90563cdcc9))
* **kube:** provision grants logs, workloads, services and rollout - and the input completes ([5f9a64f](https://github.com/this-is-tobi/rule-them-all/commit/5f9a64f600819a07646f362d1f1ff09e8d646ab2))
* **mysql,mariadb:** dump and restore a database, for a person at a terminal ([3eb384a](https://github.com/this-is-tobi/rule-them-all/commit/3eb384a9518557dc6e34d70f86416dcbef6a157a))
* **operator:** roster rows take expires= - a departure date the clock enforces ([e1040ae](https://github.com/this-is-tobi/rule-them-all/commit/e1040ae2087c6f991d0e1c4ca45bc3750c9fd32b))
* **qdrant:** dump and restore a collection as a snapshot file, for a person at a terminal ([67a68d4](https://github.com/this-is-tobi/rule-them-all/commit/67a68d45df31c8c6b5f15e2ad117a3c7612c1b8e))
* **s3:** upload a directory into a bucket - bucket.download's other half ([33671f8](https://github.com/this-is-tobi/rule-them-all/commit/33671f8994f5aa54425fc99723907247332ae169))
* **vault:** restore a snapshot into a Vault, for a person at a terminal ([b538929](https://github.com/this-is-tobi/rule-them-all/commit/b538929dec0178755381afb2c00b1551b130513e))


### Bug Fixes

* **agentlog,operator,grant:** close the branch review findings ([3f86d61](https://github.com/this-is-tobi/rule-them-all/commit/3f86d61801b257d0b5d05e074d582e0c2eab9c0f))
* **image:** rta-full carries a MariaDB client, so its dump and restore run ([e994d97](https://github.com/this-is-tobi/rule-them-all/commit/e994d97f496bce4fad4949d158a749e29747100b))
* **mcp,plugin:** ledger a handler's policy gate as refused, not failed ([87d148d](https://github.com/this-is-tobi/rule-them-all/commit/87d148d6304e9086895e6025fc30128277e40090))

## [0.3.0](https://github.com/this-is-tobi/rule-them-all/compare/v0.2.0...v0.3.0) (2026-09-02)


### Features

* **agent:** pending, show, allow and deny gain --server - consent answered where you are ([3e54ccf](https://github.com/this-is-tobi/rule-them-all/commit/3e54ccf25fe9851d769e89f0550393160980112f))
* **consent:** digest-bound answers - DecideBound pins what was read ([256e996](https://github.com/this-is-tobi/rule-them-all/commit/256e996d58a2d18e196d0a216099e897e616535b))
* **grant:** allow and revoke gain --server - grants managed where you stand ([32a01ad](https://github.com/this-is-tobi/rule-them-all/commit/32a01adf63dc0bb179bbc433bdbbbfa33a823aab))
* **grant:** grant guard on/off/status - the passphrase gate's operator surface ([62a2f7f](https://github.com/this-is-tobi/rule-them-all/commit/62a2f7f4c48d232d2ec97dd67120d69f0584b481))
* **grant:** guard signatures over grant authority, enforced on read and issue ([19e80c7](https://github.com/this-is-tobi/rule-them-all/commit/19e80c7cd6d03c0bb435dd2cc0aa116c6b1a25dc))
* **grant:** rta grant guard remote - enroll a roster as this machine's guard ([085adc2](https://github.com/this-is-tobi/rule-them-all/commit/085adc2247171b5ce394078bf3ef180cc071316c))
* **grant:** the guard gates allow, renew and agent allow --ttl ([d610461](https://github.com/this-is-tobi/rule-them-all/commit/d6104617d7c81696d18252cae8dc8e51f4ef2082))
* **guard:** operator passphrase gate - key wrapping and signatures ([96f8993](https://github.com/this-is-tobi/rule-them-all/commit/96f89935655dd99ffa47415ead004918699e7f4c))
* **guard:** remote mode - a guard whose keys live with operators elsewhere ([eed8208](https://github.com/this-is-tobi/rule-them-all/commit/eed820854fe4286879d5ac3c758aa3304f8bedec))
* **lock:** freeze one principal now - the instant path revocation was missing ([c9c9bd0](https://github.com/this-is-tobi/rule-them-all/commit/c9c9bd0a722cebebcc2c38736e20a59bba4400ec))
* **mcp:** --consent starts beside --http when --operators names who answers ([1626535](https://github.com/this-is-tobi/rule-them-all/commit/162653575b4f54d3ebee4bf39148155465da2d1f))
* **mcp:** mount the operator channel beside the MCP endpoint ([665378e](https://github.com/this-is-tobi/rule-them-all/commit/665378efcaafad1fb7e5308fdac04591ebc7bfe7))
* **mcp:** the operator channel's consent verbs - list the queue, answer a call ([d79d1a8](https://github.com/this-is-tobi/rule-them-all/commit/d79d1a8890a1a3f23f6259721fafcb74726b1611))
* **mcp:** the operator channel's mutation verbs - revoke, prepare, issue ([0965912](https://github.com/this-is-tobi/rule-them-all/commit/0965912dd26c82c70d25556c41c681c4ea435041))
* **operator,agentlog:** ledger the channel's mutations, attributed to the signing key ([fe170bc](https://github.com/this-is-tobi/rule-them-all/commit/fe170bce89cbd8a23fa6baf1c4864449fae89832))
* **operator:** role=read roster rows - enrollment that watches but cannot act ([16dfa11](https://github.com/this-is-tobi/rule-them-all/commit/16dfa1152203880ae0aca958b5274e895ebbb3a1))
* **operator:** the client side - one CLI, many servers, HITL on every call ([a309f1e](https://github.com/this-is-tobi/rule-them-all/commit/a309f1e52e2132dd178359f398bc431be47ccd20))
* **operator:** the identity layer of the remote operator channel ([bd3d558](https://github.com/this-is-tobi/rule-them-all/commit/bd3d55897fcf14e198a5cf590433745b90baa8f7))
* **tui:** bare actions - the consent pane keeps its one-key answers ([b20825c](https://github.com/this-is-tobi/rule-them-all/commit/b20825c975cde9e881dc539043fbda4ea30467f7))


### Bug Fixes

* **consent,tui:** close the stage-3 review's deferred lows - orphan sweep, bare soundness ([5b57d9c](https://github.com/this-is-tobi/rule-them-all/commit/5b57d9c2cc4701d750fe4c58cea1c676f778dded))
* **deps:** upgrade x/crypto to v0.56.0 for the ssh channel DoS advisories ([9d29e90](https://github.com/this-is-tobi/rule-them-all/commit/9d29e908a43f7394e8b7d203b17b3ca1361e8140))
* **guard,mcp:** close the roster review's lows - drift warning, honest statuses ([3aa761c](https://github.com/this-is-tobi/rule-them-all/commit/3aa761c9696c8626771fcd5ffd7d9b0da259e56c))
* **guard:** close the review findings - argv channel, silent rollback, races ([14449e0](https://github.com/this-is-tobi/rule-them-all/commit/14449e082582aa466d7d8613ceaaa812982846f7))
* **guard:** refuse a remote guard before the prompt, not after the typing ([d997519](https://github.com/this-is-tobi/rule-them-all/commit/d997519d62734e2037840b6ab11cafe5dd7852fb))
* **lockdown,mcp:** close the lock review findings - credential grammar, parked race, recovery hint ([436f1fd](https://github.com/this-is-tobi/rule-them-all/commit/436f1fdec3c3331dcc15ccaa2277d467768c53a0))
* **mcp:** classify the wired packages' refusals - the ledger and the pager were both wrong ([c246b3a](https://github.com/this-is-tobi/rule-them-all/commit/c246b3a55c5ece8e0309c7fe598a75d044ca1545))
* **operator:** close the security review's findings - above all, bind the server ([20ce35c](https://github.com/this-is-tobi/rule-them-all/commit/20ce35c1e29e44feaf6d0d819ffbb238965008f6))
* **operator:** close the stage-2 review - bind grants to their server, verify before signing ([b278c3b](https://github.com/this-is-tobi/rule-them-all/commit/b278c3b3ce21ae2590d44f4bb012d5b9ceb22a45))
* **operator:** consent verbs answer only for the server that parks ([8b48dcd](https://github.com/this-is-tobi/rule-them-all/commit/8b48dcd47c0244a640100118b0d3eac7f5259359))
* **operator:** one spelling per key - strict base64, dedup by decoded bytes ([b23259d](https://github.com/this-is-tobi/rule-them-all/commit/b23259d3cd4c5efd2ac8e580614307240fc93671))


### Code Refactoring

* **guard:** extract the passphrase-wrapped-key shape into internal/passkey ([9cc9e65](https://github.com/this-is-tobi/rule-them-all/commit/9cc9e65470f972e63ebfe19f6e04ffbe0a43958f))

## [0.2.0](https://github.com/this-is-tobi/rule-them-all/compare/v0.1.0...v0.2.0) (2026-09-02)


### Features

* **agent:** repair a record that lost only its integrity mark ([76d2ef0](https://github.com/this-is-tobi/rule-them-all/commit/76d2ef081a5bb6b1bba3620ad26e85f3e6547ecc))
* **app:** state, remove and complete profile instances from the CLI ([5de2380](https://github.com/this-is-tobi/rule-them-all/commit/5de2380fb75ccf5495a3d0542ee03adf23cf304e))
* **audit:** audit.agents --fix prints the exact edit for each finding ([9cdc272](https://github.com/this-is-tobi/rule-them-all/commit/9cdc272e0f8ce017a4c3e459038a78ccae05e010))
* **config:** instance labels in profile plugin keys ([9274d96](https://github.com/this-is-tobi/rule-them-all/commit/9274d963f4f20a93373eeed80ce63c689321b421))
* **config:** print the file's JSON Schema for editor completion ([859590c](https://github.com/this-is-tobi/rule-them-all/commit/859590cc378b0203151e153a1d89e063e98a1ff9))
* **docker:** a batteries-included image beside the narrow one ([9ac06ba](https://github.com/this-is-tobi/rule-them-all/commit/9ac06baa44eebf355bb5517d2007fb50e0e34ae3))
* **grant:** per-instance consent ([732e308](https://github.com/this-is-tobi/rule-them-all/commit/732e30857b7ba05e3f5589b9118a6320223f2ecf))
* **kv:** say which profiles use each entry, off the agent surface ([b3ac28b](https://github.com/this-is-tobi/rule-them-all/commit/b3ac28b4cdc3d0459060696168b375589eed1a53))
* **profile:** read a credential from a cluster without forcing a forward ([a2130dc](https://github.com/this-is-tobi/rule-them-all/commit/a2130dc8722799ae8049b1d4ea20ffdb4d4501a6))
* **profile:** resolve instance refs, stamp per instance ([62aec35](https://github.com/this-is-tobi/rule-them-all/commit/62aec357b4ffa4f196764761f19499ca8a559daa))
* **tui:** arm profile deletes behind a second keypress ([645b517](https://github.com/this-is-tobi/rule-them-all/commit/645b517d471e6c60e7ad8fa89a70d3a255e51208))
* **tui:** edit, pick and read profile instances ([ed2babb](https://github.com/this-is-tobi/rule-them-all/commit/ed2babb8c5710d18ee2307f02a6878fde965d9fb))


### Bug Fixes

* **agent:** measure a parked answer's origin instead of assuming a person ([0a9d29b](https://github.com/this-is-tobi/rule-them-all/commit/0a9d29b799f0ce4bfac8ecee9e18c7f9d2e60687))
* **config:** explain a repeated plugin key instead of advising rta init ([fa7c5af](https://github.com/this-is-tobi/rule-them-all/commit/fa7c5af15ea596927758be970c049ce926ba97f6))
* **docs:** stop the boundary diagram clipping its own node text ([c4ccd44](https://github.com/this-is-tobi/rule-them-all/commit/c4ccd44dd08a942736a5d46109a2c3ea0cc69f11))
* **kv:** relabel an entry without re-supplying its secret ([43af6fa](https://github.com/this-is-tobi/rule-them-all/commit/43af6faa82e208aabc80a2486f16878041335024))

## 0.1.0 (2026-09-01)


### Features

* agent consent and policy infrastructure ([8ddf46e](https://github.com/this-is-tobi/rule-them-all/commit/8ddf46ebe1adbc13dd99b9a05ab600259166533a))
* **audit:** add kube.* compliance checks - RBAC, pod security, quotas, netpol ([ea4c647](https://github.com/this-is-tobi/rule-them-all/commit/ea4c6472c6a70ff1a9991cfe4247b8bed9b9592d))
* **audit:** narrow the kube.* audits to one namespace, honestly ([d448b63](https://github.com/this-is-tobi/rule-them-all/commit/d448b6364b34c181d44d221a658e5ad0d4c124f8))
* **cnpg:** complete contexts, namespaces and cluster names ([7752761](https://github.com/this-is-tobi/rule-them-all/commit/7752761c5c239641bf030685e398ea3cf7acd924))
* **cnpg:** deepen cnpg.status to what the resource actually says ([96bc7d8](https://github.com/this-is-tobi/rule-them-all/commit/96bc7d8f3387fb969e12e0f112df8d50307d0277))
* **kube:** add kube.event.list, keyed on how long a problem has run ([018da6c](https://github.com/this-is-tobi/rule-them-all/commit/018da6cd0c71c5a94a29f9394fe1355ffa8c7595))
* **kube:** add kube.metrics.pressure and kube.pvc.usage ([986a6db](https://github.com/this-is-tobi/rule-them-all/commit/986a6db600916e384900c8ceea161408a35db132))
* **kube:** add SRE diagnostics - quotas, PVCs, metrics, cert expiry ([3bcd3d1](https://github.com/this-is-tobi/rule-them-all/commit/3bcd3d129837636c20d9101cb3938fafd3218087))
* **kube:** mint a scoped ServiceAccount identity instead of the operator's own ([e3849e3](https://github.com/this-is-tobi/rule-them-all/commit/e3849e3451fb3d78f92bfb94308c289beff946e7))
* **kube:** report node health in the overview, and add kube.node.list ([c01de18](https://github.com/this-is-tobi/rule-them-all/commit/c01de18c5d9761426ca25af3e83d4a87d59a8de4))
* **mcp:** a locality gate for capabilities that describe this machine ([352ea77](https://github.com/this-is-tobi/rule-them-all/commit/352ea775fc68568ce3ea112de6e37ef53cc2d725))
* **mcp:** add OIDC as a second bearer-auth mechanism for --http ([89fc7da](https://github.com/this-is-tobi/rule-them-all/commit/89fc7dab756711af8022af6b64d4d32bae1b2b7f))
* **mcp:** serve over HTTP, bearer-authenticated, fail-closed ([45969fd](https://github.com/this-is-tobi/rule-them-all/commit/45969fd5b1e68193b30e42b0a5a7a500d54bba57))
* **pg:** restore what pg.dump writes, closing the backup chain ([2628b08](https://github.com/this-is-tobi/rule-them-all/commit/2628b0874effe3930f169b99919c1c1dc29e491b))
* **plugin:** add outdated, a cheap label check across installed plugins ([efdad2a](https://github.com/this-is-tobi/rule-them-all/commit/efdad2accf4228fb1fa00aa4bdeffbb2ceef1c97))
* **plugin:** add SecretSlice, so a repeatable credential can be declared ([913146a](https://github.com/this-is-tobi/rule-them-all/commit/913146aa4166538f9a9eaa342074e9e328c53338))
* **profile,plugin:** trust TLS across tunneled and direct connections ([817a021](https://github.com/this-is-tobi/rule-them-all/commit/817a021723477ba64faeeb86f7d7e445669479c4))
* profiles as environments, tunnels, plugin trust, and distribution begins ([2bf9f82](https://github.com/this-is-tobi/rule-them-all/commit/2bf9f826f7dbdfe23fc10da0956370ee51aae664))
* **release:** publish a Docker image and attest release binaries ([ad7e873](https://github.com/this-is-tobi/rule-them-all/commit/ad7e8730bc844bcc3ad8a8acb0f2e5246c0d906d))
* the capability model, three surfaces, and the first built-ins ([5ee1ca0](https://github.com/this-is-tobi/rule-them-all/commit/5ee1ca013314160928f4e1391bf507b4a526806e))
* the plugin catalogue grows, remote audit, release packaging, and observability ([ce2a50b](https://github.com/this-is-tobi/rule-them-all/commit/ce2a50bde4659dea1f9e8213b938a0175ee064ea))
* the plugin SDK and host, confinement hardening, and the first plugins ([92c3425](https://github.com/this-is-tobi/rule-them-all/commit/92c342552b5393edf820af89ee0710de51e06b94))
* **tui:** allow a plugin its credential locations from the pane that shows them ([043835e](https://github.com/this-is-tobi/rule-them-all/commit/043835e797016be68d89e0e4a026fb0a4f6fa93e))


### Bug Fixes

* **agent:** agent.allow now enforces the team's never/neverProfile ceiling ([0a9565e](https://github.com/this-is-tobi/rule-them-all/commit/0a9565ea66efb2cf05262b8c8a8e23044809e6eb))
* **app:** plugin allow no longer drops earlier grants it doesn't re-list ([18d1079](https://github.com/this-is-tobi/rule-them-all/commit/18d10791764c5aba9310287484c7fd1212b262da))
* **atomicfile,consent,grant,seal,agentlog,profile,plugintrust:** bound every read of rta's own state ([fca1e33](https://github.com/this-is-tobi/rule-them-all/commit/fca1e33c2ffdff53ec827f11603c431b8eaacc76))
* **audit:** a requirements.txt pin with no version no longer panics ([a8aadcc](https://github.com/this-is-tobi/rule-them-all/commit/a8aadccd7dd7962f983c011aa148d5b0394459f2))
* **audit:** scoped npm packages no longer parse to a name OSV can't match ([5dc82bf](https://github.com/this-is-tobi/rule-them-all/commit/5dc82bf8c2e5f4c8a6a06ea6e3732852aba7d45f))
* **build:** refuse a plugin directory name the shell would expand ([f5259e7](https://github.com/this-is-tobi/rule-them-all/commit/f5259e77eb17c75f2322ba18cd1c7b06b3c3d1ee))
* **cert:** require a grant before cert.expiry dials caller-chosen hosts ([6540dc0](https://github.com/this-is-tobi/rule-them-all/commit/6540dc004b8436717a31dc998447a4ef2cbea616))
* **clipboard:** bound the clipboard-program shell-out and reap what it forked ([01e40e5](https://github.com/this-is-tobi/rule-them-all/commit/01e40e57fa65221cb00dd38ed37a6689226e5889))
* **cnpg:** refuse --namespace and --all-namespaces together ([d736016](https://github.com/this-is-tobi/rule-them-all/commit/d736016994cc0a7e0d984ad324539e48a95fc976))
* **config,profile,pluginconf:** a namespace named twice is ambiguous, not first-match-wins ([2a2fc06](https://github.com/this-is-tobi/rule-them-all/commit/2a2fc06766eb64e81056cdc4e26310b5b93deba5))
* **config:** stop honouring plugins: and dashboard: from a file nobody named ([59f1d8b](https://github.com/this-is-tobi/rule-them-all/commit/59f1d8bcdaff3cb201363d1c6a0199336272ae31))
* **consent,agentlog,seal:** close the gaps in the record's own trust machinery ([1fe573d](https://github.com/this-is-tobi/rule-them-all/commit/1fe573d5f4c6684cf49522d1b3e95cb213b36524))
* **filelock:** close breakStale's renewal race and its restore gap ([9964e93](https://github.com/this-is-tobi/rule-them-all/commit/9964e93dd2bd423ce4a74a9364e4e45f49185b92))
* **gitclone:** cap how much object data one InMemory clone may store ([fb28ae9](https://github.com/this-is-tobi/rule-them-all/commit/fb28ae98aea3bd7c6586b7e4154244be47191fd4))
* **grant,agent:** apply the team's TTL ceiling everywhere a grant is issued ([7ae2479](https://github.com/this-is-tobi/rule-them-all/commit/7ae247932938d581562cd02499bcdc420ebb5ff6))
* **grant:** a rate-exhausted grant no longer masks an unrelated missing one ([e6c4f52](https://github.com/this-is-tobi/rule-them-all/commit/e6c4f5244e4b73e49669733544d8812c03e021df))
* **grant:** grant.list no longer hands any MCP caller the whole roster ([26bb3b7](https://github.com/this-is-tobi/rule-them-all/commit/26bb3b7b022006ea7790adc054954e411ec8afda))
* **grant:** spending an unrelated grant no longer deletes a ceiling-suppressed one ([e0527c9](https://github.com/this-is-tobi/rule-them-all/commit/e0527c981bad4fcfabe219afaf60fcf7138d22ef))
* **http:** block SSRF-adjacent addresses and flag truncated bodies ([36224df](https://github.com/this-is-tobi/rule-them-all/commit/36224df5d26aed2f3447353a70d5b3fdaa9b72c3))
* **kube,cnpg,tui:** close the classes the first pass only closed instances of ([237a807](https://github.com/this-is-tobi/rule-them-all/commit/237a80732cf532e8f4ec8b3f4e931f67b3a6ede9))
* **kube:** correct cert.list's false claim that it never requests tls.key ([cecdf7c](https://github.com/this-is-tobi/rule-them-all/commit/cecdf7ce79254bb033e8217aae6507da38aa0152))
* **kube:** keep namespace completion working when both namespace flags are set ([237a807](https://github.com/this-is-tobi/rule-them-all/commit/237a80732cf532e8f4ec8b3f4e931f67b3a6ede9))
* **kube:** namespace completion contacts the cluster, so mark it Live ([4f14173](https://github.com/this-is-tobi/rule-them-all/commit/4f1417381526658c4923e8f22c202bef54114973))
* **kube:** refuse --namespace and --all-namespaces together ([72bd202](https://github.com/this-is-tobi/rule-them-all/commit/72bd202946d537eb2b3c162dd406d6c9447751a9))
* **kube:** reject a provision --ttl below Kubernetes' own 10m token floor ([4e6ea10](https://github.com/this-is-tobi/rule-them-all/commit/4e6ea106badcbd3b84b0ce9dea267a09d1b66e4a))
* **kube:** stop counting completed Jobs as unhealthy pods ([ec4cef1](https://github.com/this-is-tobi/rule-them-all/commit/ec4cef194e00c31519fb4e763b80de2d18092441))
* **kube:** stop reporting a cluster's refusal as a cluster's silence ([4b68b10](https://github.com/this-is-tobi/rule-them-all/commit/4b68b10e968a3557aafebbeb9661e1d662dfc882))
* **kube:** write the minted kubeconfig atomically rather than truncating ([e509c16](https://github.com/this-is-tobi/rule-them-all/commit/e509c16ba3aced5becd3dfbde71a61e2f15854cc))
* **kv:** garbage in kv.recipients no longer locks out the real passphrase ([048ce8a](https://github.com/this-is-tobi/rule-them-all/commit/048ce8a8f9856182736f23705d49cbd849398166))
* **mcp,agent:** audit.deps, audit.why and kv.status describe this machine too ([9b23250](https://github.com/this-is-tobi/rule-them-all/commit/9b23250b40fa3457ea372b5a2c31dfa71fb3a24f))
* **mcp,app:** refuse a group-writable token file, and stop overclaiming ([f12e48e](https://github.com/this-is-tobi/rule-them-all/commit/f12e48e06880f6f8456c6af0b1f729049143cf68))
* **mcp:** a digest pin below 8 hex chars no longer authorizes anything ([d0936ae](https://github.com/this-is-tobi/rule-them-all/commit/d0936aea3d6713d26398fb6d55787be89f66c1d4))
* **mcp:** close the auth, startup and shutdown gaps an adversarial review found ([0d4fafb](https://github.com/this-is-tobi/rule-them-all/commit/0d4fafb4f64096af621da4232a3187336186622b))
* **mcp:** recover a panicking capability instead of taking the whole server down ([81c40d4](https://github.com/this-is-tobi/rule-them-all/commit/81c40d433c10bbfe1a67130fb9ca840753d51995))
* **net:** require a grant before net.probe/net.port reach a caller-chosen host ([9cedcec](https://github.com/this-is-tobi/rule-them-all/commit/9cedcecc0e2536747a40aacbfa19ca2f01cafbfa))
* **pathguard:** refuse a UNC path before resolving it ([4bf8e75](https://github.com/this-is-tobi/rule-them-all/commit/4bf8e754c51ba1e80903990489a0b9cc7c42a728))
* **pg:** stop authenticating from the operator's ambient ~/.pgpass ([28e9d9d](https://github.com/this-is-tobi/rule-them-all/commit/28e9d9d89d712bb74c61f6e744233b47c5ef3260))
* **plugin,profile:** distribution hardening — credential needs, index manifests, profile repair ([580c34d](https://github.com/this-is-tobi/rule-them-all/commit/580c34d78c1c290f12b966a21622a375db4d572d))
* **plugin:** cap identifier length and one capability's input/option count ([034f26c](https://github.com/this-is-tobi/rule-them-all/commit/034f26ca876ff4c5e9f948b2f3bd440f1024d112))
* **plugindist:** validate what git may clone, and confine file:// to local indexes ([b83afc0](https://github.com/this-is-tobi/rule-them-all/commit/b83afc0723f9d6bc8c36be6109508a4c4b29da95))
* **plugintrust:** refuse an ambiguous digest prefix instead of taking all of it ([f3f3814](https://github.com/this-is-tobi/rule-them-all/commit/f3f38149a12c61b9a65e68a5f113789d5e57fd56))
* **policy,plugindist:** guard every YAML decode against alias expansion ([722248b](https://github.com/this-is-tobi/rule-them-all/commit/722248b3507494738563f4bd32232375e5ad67d3))
* **policy:** stop hand-duplicating plugin.Namespace, which had drifted ([6da3ead](https://github.com/this-is-tobi/rule-them-all/commit/6da3ead556dd9461e8d6f13926aaae12653de0c8))
* **render:** close a markdown injection gap and add csv formula-injection defense ([ca1b5c6](https://github.com/this-is-tobi/rule-them-all/commit/ca1b5c6848ea118c3fc697e366e290073a00ca94))
* **render:** escape the markdown fields that only look like identifiers ([74162e3](https://github.com/this-is-tobi/rule-them-all/commit/74162e3752fdf8ca50fdc28922e8837c95d78ffc))
* **s3:** bound copy, rename and rm to the record their grant names ([4933cf1](https://github.com/this-is-tobi/rule-them-all/commit/4933cf1db53ec977fa5d21dc417c93fce21995fb))
* **sys:** report the CPU model on arm64 and the disk in a container ([a3dae6b](https://github.com/this-is-tobi/rule-them-all/commit/a3dae6b6e80d31eecf8746466e5b9c193eb69dab))
* **todo,note:** concurrent writes to the same store no longer lose one ([dedb45f](https://github.com/this-is-tobi/rule-them-all/commit/dedb45f929a898368f1da026dade3c4d1bab27ae))
* **toolcall:** enforce Options on Int, Float and Bool fields too ([7e5df92](https://github.com/this-is-tobi/rule-them-all/commit/7e5df92b019941399d72926e7b66bda05a831907))
* **tui,app:** say the real reason a plugin has no dashboard tile ([9aaee51](https://github.com/this-is-tobi/rule-them-all/commit/9aaee51beb7cc827ff8d86aef35ad3c6daa19014))
* **tui:** "e" no longer shadows edit-inputs, and duplicate tiles no longer swap results ([4fbc57e](https://github.com/this-is-tobi/rule-them-all/commit/4fbc57e911e15fef0568a6abf8caf73874ed57a6))
* **tui:** edit-inputs no longer reseeds a Secret field with the last run's plaintext ([0acf386](https://github.com/this-is-tobi/rule-them-all/commit/0acf386e1163ca0bf62db1be328d1267ea7f1743))
* **tui:** let the search bar delete words and clear the line ([fc93ebf](https://github.com/this-is-tobi/rule-them-all/commit/fc93ebf0ab39d90dca11092ff9243e44f81d4985))
* **tunnel:** a splice that loses the closing race no longer leaks pipe fds ([cda3818](https://github.com/this-is-tobi/rule-them-all/commit/cda3818c26b955a657a5426214f3764111c70429))
* **tunnel:** refuse a kube coordinate segment that begins with a dash ([f3308b5](https://github.com/this-is-tobi/rule-them-all/commit/f3308b56cd5c6159cfc1c1609470f723fbbcb415))
