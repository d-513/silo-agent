package catalog

// shipped are the tree hashes of the catalog skills as releases from before
// the seed log shipped them (treeHash). An install of those has no record of
// what was copied in, so a library skill is known to be untouched by being
// one of these. Nothing is added here any more: the log covers what follows.
var shipped = map[string]bool{
	"0c408d548a079944e85f3a77ec48735658e468dd76d6d2422ecd77d326a44d34": true, // images
	"60a7f3c213935f02a418eb79f29332d6cbb9232ae6c984e1a4f309a464d5491a": true, // pdf
	"eeb4b50713a053b807a69f6509c8fe2bcf6ed5257d381aa871adbc95d2871bb0": true, // pdf
	"0a56d04f4ea916329dff3a9604e99e963273d877ca69948746eb866a12c78178": true, // presentations
	"646142a5c854693b768121003d5f9c7ce7188587991839d7bcc9a0dfcc751feb": true, // presentations
	"b5c9d59f76b22b32e2e41484fea623bf11d1f2c1ba5e889e509df9639c6ca20a": true, // presentations
	"b77f25b9f08cd46782d4bf439eaf5a50611f96c9328ff1db5a1ec85de742832d": true, // presentations
	"20575939c1433105d21d3d1bdda78d6039f9b0d3b44e26c31416f25f6a0b3871": true, // product-self-knowledge
	"2236439c01abecab9217257df87bee706dbf29fe346d4688e0e3f201500242c3": true, // product-self-knowledge
	"282e5f99622cb410cd3e52f0e62d46432305c72b95af51f6fe13622b076a3d54": true, // product-self-knowledge
	"765a3c8fbf56c195baa2d40b01181fab356d744a8043b67d64a7b13001415d35": true, // product-self-knowledge
	"c48609e53ec0acd378c2458213594002e5dc9a7c876172aa11d0aa39913339a7": true, // product-self-knowledge
	"f9de49097ca0d1e002284f98ae4fd386cd07d6084e99ff5ae25829c66d60eeff": true, // product-self-knowledge
	"fcabaa9bb2bf146fb9656ddd79fc7280834b6d1798330528fcd756489216ee28": true, // product-self-knowledge
	"f700054f0decc79b473eb1d9959cba3f5e4c4ce61a4013a9284141a285f0e1c9": true, // reading-images
	"6eb2ee50808921ed75f8e3710dd6da39aff4850ceb3d75e8b1aad61f8f04e64a": true, // reading-pdf
	"8cbffc643bd55b3fed30fdcd5eb56a76e5c10ae4fffd2289ba5e09e1ad93626f": true, // reading-presentations
	"0f75dbd881bf623e87bd81c5ed48ead99d69ed4acb8ebb4f9a3ff5b0b1a9e3d0": true, // reading-spreadsheets
	"39a3318b5d4c6ac97b9052e5b6064df7eac84b0066a144e4409fc682670e4c8c": true, // reading-word
	"2cea362086a11c559dc880238f159a87ff638f3d048f0aa3238fc986c9be5e43": true, // spreadsheets
	"b41f221e412b7994da3a64918f9490465f4cad0e5eae59a8c0a78227b46aeb3a": true, // spreadsheets
	"f6b76901a4e6817a2a183b412e9c5be5c9801cbb920f0cb1f181be4c1cecf936": true, // spreadsheets
	"7b2b9dab9fda73b8f0e96a92813395c2c60f1eb29b33e73668377ba47c46ff39": true, // word
	"edd6c397d18bc63ab17a1309768ce8a9b89ad12cdd45640cac470f7d93be5fe6": true, // word
}
