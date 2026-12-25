package boost

import (
	"fmt"
	"sync"
	"time"

	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
)

var mutex sync.Mutex

const errorNoContract string = "contract doesn't exist"
const errorNotStarted string = "contract not started"
const errorContractFull string = "contract is full"
const errorNoFarmer string = "farmer doesn't exist"
const errorUserInContract string = "farmer already in contract"
const errorUserNotInContract string = "farmer not in contract"
const errorBot string = "cannot be a bot"
const errorContractEmpty = "contract doesn't have farmers"
const errorContractNotStarted = "contract hasn't started"
const errorContractAlreadyStarted = "contract already started"
const errorAlreadyBoosted = "farmer boosted already"
const errorNotContractCreator = "restricted to contract creator"

//const errorContractNotWaiting = "contract not in waiting state"

const defaultFamerTokens = 6
const signupThreadBackstopDuration = 7 * 24 * time.Hour
const predictedPastContractMaxDuration = 21 * 24 * time.Hour

var boostIconName = "🚀"     // For Reaction tests
var boostIconReaction = "🚀" // For displaying
var boostIcon = "🚀"         // For displaying

// Create a slice with the names of the ContractState const names
var contractStateNames = []string{
	"ContractStateSignup",
	"ContractStateFastrun",
	"ContractStateWaiting",
	"ContractStateCompleted",
	"ContractStateArchive",
	"ContractStateDeprecated",
	"ContractStateBanker",
}

var contractPlaystyleNames = []string{
	"Unset",
	"Chill",
	"ACO",
	"Fastrun",
	"Leaderboard",
	"GG Rerun",
}

var contractOrderNames = []string{
	"Signup",                // ContractOrderSignup
	"Reverse",               // ContractOrderReverse
	"Random",                // ContractOrderRandom
	"",                      // 3 (deprecated)
	"Time-Based",            // ContractOrderTimeBased
	"ELR",                   // ContractOrderELR
	"TVal",                  // ContractOrderTVal
	"Token-Ask",             // ContractOrderTokenAsk
	"TE",                    // ContractOrderTE
	"Fuzzy TE",              // ContractOrderTEFuzzy
	"Manual",                // ContractManualOrder
	"Boosting IHR",          // ContractOrderIHR
	"Fuzzy IHR",             // ContractOrderIHRFuzzy
	"Custom",                // ContractOrderCustom
	"Wonky Optimized Ordering", // ContractOrderOptimized
}

var contractFlagNames = []struct {
	Flag int64
	Name string
}{
	{ContractFlagBanker, "Banker"},
	{ContractFlag4Tokens, "4-token"},
	{ContractFlag6Tokens, "6-token"},
	{ContractFlag8Tokens, "8-token"},
	{ContractFlagDynamicTokens, "Dynamic-tokens"},
	{ContractFlagThresholdTokens, "Threshold-tokens"},
}

// Constnts for the contract
const (
	ContractOrderSignup    = 0  // Signup order
	ContractOrderReverse   = 1  // Reverse order
	ContractOrderRandom    = 2  // Randomized when the contract starts. After 20 minutes the order changes to Sign-up.
	ContractOrderTimeBased = 4  // Time based order
	ContractOrderELR       = 5  // ELR based order
	ContractOrderTVal      = 6  // Token Value based order
	ContractOrderTokenAsk  = 7  // Token Ask order, less tokens boosts earlier
	ContractOrderTE        = 8  // Truth Egg based order
	ContractOrderTEFuzzy   = 9  // Truth Egg + randomization
	ContractManualOrder    = 10 // Manual order set by contract creator
	ContractOrderIHR       = 11 // IHR based order
	ContractOrderIHRFuzzy  = 12 // Fuzzy IHR based order
	ContractOrderCustom    = 13 // Custom boost order using comparison language
	ContractOrderOptimized = 14 // Smith's rule: delivery rate per optimal token count

	ContractStateSignup    = 0 // Contract is in signup phase
	ContractStateFastrun   = 1 // Contract in Boosting as fastrun
	ContractStateWaiting   = 2 // Waiting for other(s) to join
	ContractStateCompleted = 3 // Contract is completed
	ContractStateArchive   = 4 // Contract is ready to archive
	//ContractStateDeprecated       = 5 // Deprecated
	ContractStateBanker = 6 // Contract is Boosting with Banker

	BoostStateUnboosted = 0 // Unboosted
	BoostStateTokenTime = 1 // TokenTime or turn to receive tokens
	BoostStateBoosted   = 2 // Boosted

	BoostOrderTimeThreshold = 20 // minutes to switch from random or fair to signup

	// These are used for the /speedrun command
	SpeedrunStyleBanker  = 0
	SpeedrunStyleFastrun = 1

	SinkBoostFollowOrder = -1 // Follow the order
	SinkBoostFirst       = 0  // First position
	SinkBoostLast        = 1  // Last position

	// These are an int64 flaglist to construct the style of the contract
	ContractFlagNone            = 0x0000
	ContractFlagCrt             = 0x0001
	ContractFlagSelfRuns        = 0x0002
	ContractFlag6Tokens         = 0x0100
	ContractFlag8Tokens         = 0x0200
	ContractFlagDynamicTokens   = 0x0400
	ContractFlag4Tokens         = 0x0800
	ContractFlagThresholdTokens = 0x1000
	ContractFlagFastrun         = 0x4000
	ContractFlagBanker          = 0x8000
	ContractFlagAMQP            = 0x20000
	ContractFlagAwayWatch       = 0x40000

	ContractStyleFastrun       = ContractFlagFastrun
	ContractStyleFastrunBanker = ContractFlagBanker
	//ContractStyleSpeedrunBoostList = ContractFlagCrt | ContractFlagFastrun
	//ContractStyleSpeedrunBanker    = ContractFlagCrt | ContractFlagBanker

	ContractPlaystyleUnset          = 0 // Unset
	ContractPlaystyleChill          = 1 // Chill
	ContractPlaystyleACOCooperative = 2 // ACO Cooperative
	ContractPlaystyleFastrun        = 3 // Fastrun
	ContractPlaystyleLeaderboard    = 4 // Leaderboard
	ContractPlaystyleGGRerun        = 5 // GG Rerun
)

// PredictionInfo holds cached data for predicted contracts
type PredictionInfo struct {
	ContractID string
	Name       string
	EggName    string
}

// CompMap is a cached set of components for this contract
type CompMap struct {
	Emoji          string
	ID             string
	Name           string
	Style          dc.ButtonStyle
	CustomID       string
	ComponentEmoji *dc.Emoji
}

// TokenUnit holds the data for each token
type TokenUnit struct {
	Time   time.Time // Time token was received
	Value  float64   // Last calculated value of the token
	UserID string    // Who sent or received the token
	Serial string    // Serial number of the token
}

// ArtifactSet holds the data for each set of artifacts
type ArtifactSet struct {
	Artifacts []ei.Artifact
	LayRate   float64
	ShipRate  float64
}

// ContractAvailability holds the data for a user's availability for a contract
type ContractAvailability struct {
	Contract  []string // list of contractIDs they want to run
	Timeslots []string // list of timeslots they are available for, in the format "Monday 9-11am PT"
}

// Booster holds the data for each booster within a Contract
type Booster struct {
	UserID      string // Egg Farmer
	GlobalName  string
	UserName    string
	ChannelName string
	GuildID     string // Discord Guild where this User is From
	GuildName   string
	Ping        bool      // True/False
	Register    time.Time //o Time Farmer registered to boost

	Name          string
	Unique        string
	Nick          string
	Mention       string // String which mentions user
	Color         int
	Alts          []string // Array of alternate ids for the user
	AltController string   // User ID of the controller of this alternate
	IsAlt         bool     // True if designated as an alternate account in this contract
	IsHelper      bool     // True if designated as a helper in this contract
	BoostRole     string   `json:"BoostRole,omitempty"` // Boost order role: "SiaB", "Main" (default/empty), "Helper", or "Quant"

	BoostState             int                  // Indicates if current booster
	TokensReceived         int                  // indicate number of boost tokens
	TokensWanted           int                  // indicate number of boost tokens
	TokenValue             float64              // Current Token Value
	TokenRequestFlag       bool                 // Flag to indicate if the token request is active
	StartTime              time.Time            // Time Farmer started boost turn
	EndTime                time.Time            // Time Farmer ended boost turn
	Duration               time.Duration        // Duration of boost
	BoostingTokenTimestamp time.Time            // When the boosting token was last received
	VotingList             []string             // Record list of those that voted to boost
	RunChickensTime        time.Time            // Time Farmer triggered chicken run reaction
	CRCompletedShown       bool                 // Whether CR completion was shown in a green-bar CR message
	LastCRAttempt          time.Time            // Time user last clicked the CR button (when not boosted)
	RanChickensOn          []string             // Array of users that the farmer ran chickens on
	RanChickensAllSticky   bool                 // Whether CR clicks automatically mark all linked accounts for this contract
	BoostTriggerTime       time.Time            // Used for time remaining in boost
	Hint                   []string             // Used to track which hints have been given
	ArtifactSet            ArtifactSet          // Set of artifacts for this booster
	EstDurationOfBoost     time.Duration        // Estimated duration of the boost
	EstEndOfBoost          time.Time            // Estimated end of the boost
	EstRequestChickenRuns  time.Time            // Estimated time to request chicken runs
	Ultra                  bool                 // Does this player have Ultra
	TECount                int                  // Truth Egg Count
	IHRRate                float64              // Internal Hatchery Rate for IHR Order
	IHRCalcLog             string               // Plain text log of IHR calculation details
	FuzzyOffset            float64              // Fuzzy random offset applied during fuzzy TE or IHR ordering
	Availability           ContractAvailability // Availability for contracts
	NonTokenReactionTimes  []time.Time          // Timestamps of no-token button interactions
	NonTokenMsgID          string               // Last ephemeral message ID for user reaction summary log
	DisableEphemeralLog    bool                 // Toggle for user ephemeral reaction summary log
	DisableBoostSchedule   bool                 // Toggle for user ephemeral boost schedule response on 🚀
	BoostScheduleMsgID     string               `json:"-"`                               // Ephemeral message ID for active boost schedule
	BoostScheduleToken     string               `json:"-"`                               // Interaction token for active boost schedule
	BoostScheduleAppID     string               `json:"-"`                               // Application ID for active boost schedule
	BoostScheduleUpdated   bool                 `json:"-"`                               // Whether an updated boost schedule message has been sent
	BoostVerifyRetries     int                  `json:"-"`                               // Count of verification retries for unverified boosts
	VerifiedBoostMulti     float64              `json:"verified_boost_multi,omitempty"`  // Active boost multiplier verified from coop_status
	VerifiedBoostIcons     string               `json:"verified_boost_icons,omitempty"`  // Active boost icons verified from coop_status
	VerifiedBoostOverride  bool                 `json:"-"`                               // Force using VerifiedBoostMulti even for non-standard paid boost combinations
	VerifiedTokensSpent    int                  `json:"verified_tokens_spent,omitempty"` // Boost tokens spent verified from coop_status
	VerifiedPopulation     float64              `json:"verified_population,omitempty"`   // Farm population verified from coop_status
	VerifiedAt             time.Time            `json:"verified_at,omitempty"`           // Timestamp when boost/population were verified
	PreviousScore          float64              `json:"previous_score,omitempty"`        // CXP score from previous time player ran contract
	LastAPIDuration        time.Duration        `json:"-"`                               // Latency of the most recent coop_status API request
}

// DisplayName returns the booster's display name, falling back through Nick, Name, UserName, GlobalName, and UserID.
func (b *Booster) DisplayName() string {
	if b == nil {
		return ""
	}
	if b.Nick != "" {
		return b.Nick
	}
	if b.Name != "" {
		return b.Name
	}
	if b.UserName != "" {
		return b.UserName
	}
	if b.GlobalName != "" {
		return b.GlobalName
	}
	return b.UserID
}

// GuildRole identifies the Discord role used for contract pings.
//
// Only the ID and Name of a role are ever needed, so this holds those directly
// rather than embedding a library type. LocationData is persisted as JSON inside
// the Contract blob, and keeping a local type here means the stored shape does not
// change when the Discord library is updated or replaced.
//
// The `id` and `name` JSON tags match the ones the library uses, so contracts
// written before this type existed still unmarshal without a data migration.
type GuildRole struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Mention returns the Discord mention string for the role.
func (r GuildRole) Mention() string {
	return fmt.Sprintf("<@&%s>", r.ID)
}

// guildRoleFromDiscord converts a role returned by the Discord API into the
// stored representation. A nil role yields the zero value.
func guildRoleFromDiscord(role *dc.Role) GuildRole {
	if role == nil {
		return GuildRole{}
	}
	return GuildRole{ID: role.ID, Name: role.Name}
}

// LocationData holds server specific Data for a contract
type LocationData struct {
	GuildID           string
	GuildName         string
	ChannelID         string // Contract Discord ThreadID
	ChannelMention    string // Mention string for the thread
	GuildContractRole GuildRole
	RoleManagedByBot  bool // True when the contract role name/role is created or managed by the bot
	RoleMention       string
	ListMsgID         string   // Message ID for the Last Boost Order message
	ReactionID        string   // Message ID for the reaction Order String
	MessageIDs        []string // Array of message IDs for any contract message
	TokenXStr         string   // Emoji for Token
	TokenXReactionStr string   // Emoji for Token Reaction
}

// BankerInfo holds information about contract Banker
type BankerInfo struct {
	CurrentBanker      string // Current Banker
	BoostingSinkUserID string // Boosting Sink User ID
	PostSinkUserID     string // Sink End of Contract User ID
	SinkBoostPosition  int    // Sink Boost Position
}

// Contract is the main struct for each contract
type Contract struct {
	ContractHash              string // ContractID-CoopID
	Location                  []*LocationData
	CreatorID                 []string         // Slice of creators
	BannerURL                 string           // URL for the contract banner
	ContractID                string           // Contract ID
	CoopID                    string           // CoopID
	PredictionSignup          bool             // True if this contract is/was a prediction
	WasPredictedContract      bool             // True if this contract was created as a prediction contract
	PredictionsList           []string         // List of predictions for this contract
	PredictionInfo            []PredictionInfo // Cached info for predictions
	SeasonalScoring           int              // 1 = new scoring
	Name                      string
	Description               string
	Egg                       int32
	EggName                   string
	EggEmoji                  string
	TokenStr                  string // Emoji for Token
	ChickenRuns               int    // Number of Chicken Runs for this contract
	ChickenRunCooldownMinutes int
	MinutesPerToken           int
	EstimatedDuration         time.Duration
	CompletionDuration        time.Duration
	EstimatedEndTime          time.Time
	EstimatedDurationValid    bool
	ThreadName                string
	ThreadRenameTime          time.Time
	ThreadRenameFinalized     bool
	EstimateUpdateTime        time.Time
	LastLobbyPingTime         time.Time
	TimeBoosting              time.Time // When the contract boost started

	CoopSize                   int
	Ultra                      bool
	UltraCount                 int
	Style                      int64 // Mask for the Contract Style
	PlayStyle                  int   // Playstyle of the contract
	NewToPlayStyle             bool  // Someone in the contract is new to this playstyle
	ThresholdTokensX           int   // X tokens for >= A TE
	ThresholdTokensY           int   // Y tokens < A TE
	ThresholdTokensA           int   // A TE threshold
	LengthInSeconds            int
	BoostOrder                 int // How the contract is sorted
	OriginalBoostOrder         int // Original sort order before transitioning to Signup
	BoostVoting                int
	CurrentBoosterUserID       string    // Current booster UserID (source of truth)
	BoostPosition              int       // Starting Slot
	State                      int       // Boost Completed
	StartTime                  time.Time // When Contract is started
	EndTime                    time.Time // When final booster ends
	PlannedStartTime           time.Time // Parameter start time
	ActualStartTime            time.Time // Actual start time for token tracking
	ValidFrom                  time.Time // Base time used for offsets (9 AM PT of creation day)
	RegisteredNum              int
	PreviousScore              map[string]float64     `json:"previous_score,omitempty"` // Previous CXP score by UserID
	Modifiers                  []AMQPContractModifier `json:"modifiers,omitempty"`      // Active contract modifiers
	Boosters                   map[string]*Booster    // Boosters Registered
	CRMessageIDs               map[string]string      // CR reqest messageIDs
	CRActiveRequesters         []string               // User IDs of requesters currently active in CR message
	CRNoticeCount              int                    // Number of times CR dialog has been displayed
	WaitlistBoosters           []string               // Waitlist of UserID's
	Order                      []string
	OriginalOrder              []string   // Initial sorted order when contract boosting starts
	BoostedOrder               []string   // Actual order of boosting
	OrderRevision              int        // Incremented when Order is changed
	Banker                     BankerInfo // Banker for the contract
	TokenLog                   []ei.TokenUnitLog
	LastPublishedTokenLogIndex int            `json:"last_published_token_log_index"`
	LastPublishedStates        map[string]int `json:"last_published_states"`
	TokensPerMinute            float64
	CalcOperations             int
	CalcOperationTime          time.Time
	CoopTokenValueMsgID        string
	LastWishPrompt             string             // saved prompt for this contract
	LastInteractionTime        time.Time          // last time the contract was drawn
	buttonComponents           map[string]CompMap // Cached components for this contract
	HelpGuidanceUntil          time.Time          // Show bottom guidance while now is before this timestamp
	NewFeature                 int                // Used to slide in new features
	CustomOrderLines           []string           // Custom boost order rules (up to 4 rows)
	CustomOrderName            string             // Custom boost order name
	DynamicData                *DynamicTokenData
	LastSaveTime               time.Time // The last time the contract was saved
	ThematicComplaints         []string  `json:"thematic_complaints,omitempty"`

	renameTimer               *time.Timer
	deferFirstBoostCoopStatus bool
	LastAPIDuration           time.Duration `json:"-"`
	mutex                     sync.Mutex    // Keep this contract thread safe
}

// Bookmark represents a bookmark for a specific channel in the dashboard
type Bookmark struct {
	ChannelID   string    `json:"channel_id"`
	GuildID     string    `json:"guild_id,omitempty"`
	GuildName   string    `json:"guild_name,omitempty"`
	ChannelName string    `json:"channel_name,omitempty"`
	Timestamp   time.Time `json:"timestamp"`
}

// ExternalContractBookmark represents a bookmark for an external contract
type ExternalContractBookmark struct {
	ContractID  string    `json:"contract_id"`
	CoopID      string    `json:"coop_id"`
	ChannelID   string    `json:"channel_id"`
	GuildID     string    `json:"guild_id,omitempty"`
	GuildName   string    `json:"guild_name,omitempty"`
	ChannelName string    `json:"channel_name,omitempty"`
	Timestamp   time.Time `json:"timestamp"`
}
